package kagent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/ember-workbench/briquettes/internal/agents"
)

type recorder struct {
	agent    atomic.Pointer[agents.Agent]
	harness  atomic.Pointer[agents.Harness]
	attempts atomic.Int32
	changes  chan string
}

func (r *recorder) Active(context.Context, string) ([]agents.Key, error) {
	return []agents.Key{{Kind: agents.AgentKind, Name: "gone"}}, nil
}
func (r *recorder) ApplyAgent(_ context.Context, name string, a *agents.Agent) error {
	if a == nil {
		r.changes <- "absent " + name
		return nil
	}
	if r.attempts.Add(1) == 1 {
		return errors.New("temporary failure")
	}
	r.agent.Store(a)
	r.changes <- fmt.Sprint(name, " ", uuid.UUID(a.ID), " ", a.HarnessName, " ", a.ObservedGeneration)
	return nil
}
func (r *recorder) ApplyHarness(_ context.Context, name string, h *agents.Harness) error {
	if h == nil {
		r.changes <- "absent " + name
	} else {
		r.harness.Store(h)
		r.changes <- name + " " + h.Runtime
	}
	return nil
}

func TestController(t *testing.T) {
	t.Run("status change", func(t *testing.T) { exerciseController(t, false) })
	t.Run("empty namespace", func(t *testing.T) { exerciseController(t, true) })
}

func exerciseController(t *testing.T, empty bool) {
	const agent = `{"apiVersion":"api.kagent.dev/v1alpha3","kind":"Agent","metadata":{"name":"review","namespace":"team","uid":"87a97fd0-2713-49da-9277-1645509efd25","resourceVersion":"%d"},"spec":{"harnessRef":{"name":"shared"}},"status":{"observedGeneration":%d,"desiredRevision":"next","latestSuccessfulRevision":"prior","warnings":["warning"],"workloadImage":"agent-image","conditions":[{"type":"Ready","status":"False","reason":"Failed","message":"update failed","observedGeneration":1,"lastTransitionTime":"2026-01-01T00:00:00Z"}]}}`
	const harness = `{"apiVersion":"api.kagent.dev/v1alpha3","kind":"Harness","metadata":{"name":"shared","namespace":"team","uid":"4476eeb0-f9c0-4747-b1be-b57798e1cbdd","resourceVersion":"1"},"spec":{"codex":{},"workload":{"image":"runtime-image"}}}`
	update := make(chan struct{})
	blocked := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, obj := "Agent", fmt.Sprintf(agent, 1, 1)
		switch r.URL.Path {
		case "/apis/api.kagent.dev/v1alpha3/namespaces/team/harnesses":
			kind, obj = "Harness", harness
		case "/apis/api.kagent.dev/v1alpha3/namespaces/team/agents":
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if empty {
			obj = ""
			if kind == "Agent" {
				select {
				case blocked <- struct{}{}:
				default:
				}
				select {
				case <-r.Context().Done():
					return
				case <-release:
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("watch") != "true" {
			fmt.Fprintf(w, `{"apiVersion":"api.kagent.dev/v1alpha3","kind":"%sList","metadata":{"resourceVersion":"1"},"items":[%s]}`, kind, obj)
			return
		}
		if r.URL.Query().Get("sendInitialEvents") == "true" {
			if !empty {
				fmt.Fprintf(w, "{\"type\":\"ADDED\",\"object\":%s}\n", obj)
			}
			fmt.Fprintf(w, `{"type":"BOOKMARK","object":{"apiVersion":"api.kagent.dev/v1alpha3","kind":"%s","metadata":{"resourceVersion":"1","annotations":{"k8s.io/initial-events-end":"true"}}}}`+"\n", kind)
		}
		w.(http.Flusher).Flush()
		if path.Base(r.URL.Path) == "agents" {
			select {
			case <-r.Context().Done():
				return
			case <-update:
			}
			fmt.Fprintf(w, "{\"type\":\"MODIFIED\",\"object\":%s}\n", fmt.Sprintf(agent, 2, 2))
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	options, err := Options("team", "test")
	require.NoError(t, err)
	require.True(t, options.LeaderElection)
	require.Equal(t, "team", options.LeaderElectionNamespace)
	require.Equal(t, "test", options.LeaderElectionID)
	options.LeaderElection = false
	options.Controller.SkipNameValidation = ptr.To(true)
	options.MapperProvider = func(*rest.Config, *http.Client) (meta.RESTMapper, error) {
		mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{api.GroupVersion})
		for _, kind := range []string{"Agent", "Harness"} {
			mapper.Add(api.GroupVersion.WithKind(kind), meta.RESTScopeNamespace)
		}
		return mapper, nil
	}
	mgr, err := ctrl.NewManager(&rest.Config{Host: srv.URL}, options)
	require.NoError(t, err)
	rec := &recorder{changes: make(chan string, 10)}
	require.NoError(t, Register(mgr, "team", rec, rec))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()
	defer func() { cancel(); require.NoError(t, <-done) }()
	next := func() string {
		select {
		case v := <-rec.changes:
			return v
		case <-ctx.Done():
			t.Fatal("missing change")
			return ""
		}
	}
	if empty {
		select {
		case <-blocked:
		case <-ctx.Done():
			t.Fatal("initial read missing")
		}
		select {
		case v := <-rec.changes:
			t.Fatalf("premature change %s", v)
		case <-time.After(150 * time.Millisecond):
		}
		close(release)
		require.Equal(t, "absent gone", next())
		return
	}
	require.ElementsMatch(t, []string{"absent gone", "shared codex", "review 87a97fd0-2713-49da-9277-1645509efd25 shared 1"}, []string{next(), next(), next()})
	a := rec.agent.Load()
	require.Equal(t, "next", a.DesiredRevision)
	require.Equal(t, "prior", a.LatestSuccessfulRevision)
	require.Equal(t, []string{"warning"}, a.Warnings)
	require.Equal(t, "agent-image", a.WorkloadImage)
	require.Equal(t, "runtime-image", rec.harness.Load().WorkloadImage)
	require.Len(t, a.Conditions, 1)
	c := a.Conditions[0]
	require.Equal(t, "Ready", c.Type)
	require.Equal(t, "False", c.Status)
	require.Equal(t, "Failed", c.Reason)
	require.Equal(t, "update failed", c.Message)
	require.Equal(t, int64(1), c.ObservedGeneration)
	require.Equal(t, "2026-01-01T00:00:00Z", c.LastTransitionTime.UTC().Format(time.RFC3339))
	close(update)
	require.Equal(t, "review 87a97fd0-2713-49da-9277-1645509efd25 shared 2", next())
}

type failedCache struct {
	client.Reader
	err error
}

func (c failedCache) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return c.err
}

func TestReadFailureDoesNotArchive(t *testing.T) {
	cause := errors.New("sensitive provider response")
	rec := &recorder{changes: make(chan string, 2)}
	r := reconciler{cache: failedCache{err: cause}, namespace: "team", commands: rec}
	for _, kind := range []agents.Kind{agents.AgentKind, agents.HarnessKind} {
		_, err := r.Reconcile(t.Context(), agents.Key{Kind: kind, Name: "shared"})
		require.ErrorIs(t, err, cause)
		require.NotContains(t, err.Error(), cause.Error())
	}
	require.Empty(t, rec.changes)
}
