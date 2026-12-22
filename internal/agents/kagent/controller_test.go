package kagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/go-logr/logr"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
)

type recorder struct {
	servers    []agents.MCPServer
	policy     *agents.EgressPolicy
	agent      *agents.Agent
	harness    *agents.Harness
	template   *agents.AgentTemplate
	model      *agents.ModelConfig
	libraryErr error
	writes     int
}

func (r *recorder) ApplyAgent(_ context.Context, _ string, a *agents.Agent) error {
	r.agent = a
	r.writes++
	return nil
}

func (r *recorder) ApplySandboxTemplate(context.Context, string, *agents.SandboxTemplate) error {
	r.writes++
	return nil
}

func (r *recorder) ApplyHarness(_ context.Context, _ string, h *agents.Harness) error {
	r.harness = h
	r.writes++
	return nil
}

func (r *recorder) ApplyTemplate(_ context.Context, _ string, t *agents.AgentTemplate) error {
	r.template = t
	r.writes++
	return nil
}

func (r *recorder) ApplyModel(_ context.Context, _ string, m *agents.ModelConfig) error {
	r.model = m
	r.writes++
	return nil
}

func (r *recorder) ApplyPolicy(_ context.Context, _ string, p *agents.EgressPolicy) error {
	r.policy = p
	r.writes++
	return nil
}

func (r *recorder) ApplyLibrary(context.Context, string, *agents.PromptLibrary) error {
	r.writes++
	return r.libraryErr
}

func TestLibraryWriteFailureLog(t *testing.T) {
	const body = "private prompt text"
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "shared", Namespace: "team", UID: "4b800d67-4882-4c65-a6ac-adca91870b9c", Labels: map[string]string{"kagent.dev/prompt-library": "true"}},
		Data:       map[string]string{"system": body},
	}
	cause := errors.New("rejected row containing " + body)
	r := reconciler{cache: testCache(t).WithObjects(cm).Build(), namespace: "team", commands: &recorder{libraryErr: cause}}
	_, err := r.Reconcile(t.Context(), agents.Key{Kind: agents.LibraryKind, Name: cm.Name})
	require.ErrorIs(t, err, cause)

	var logs bytes.Buffer
	logger := logr.FromSlogHandler(slog.NewJSONHandler(&logs, nil))
	logger.Error(err, "Reconciler error")
	require.Contains(t, logs.String(), cm.Name)
	require.Contains(t, logs.String(), "apply observation")
	require.NotContains(t, logs.String(), body)
}

func TestReconcileFailureCategories(t *testing.T) {
	key := agents.Key{Kind: agents.DiscoveryKind, Name: "team"}
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{&sourceError{"list MCP servers", status.Error(codes.PermissionDenied, "private")}, "list MCP servers: access denied"},
		{&sourceError{"list MCP servers", context.DeadlineExceeded}, "list MCP servers: timeout"},
		{fmt.Errorf("private: %w", apperr.ErrUnavailable), "apply observation: unavailable"},
		{fmt.Errorf("private: %w", apperr.ErrInvalid), "apply observation: invalid observation"},
	} {
		err := &changeError{key, tc.cause}
		require.ErrorContains(t, err, tc.want)
		require.NotContains(t, err.Error(), "private")
	}
}

func testCache(t *testing.T) *fake.ClientBuilder {
	t.Helper()
	opts, err := Options("team", "test")
	require.NoError(t, err)
	return fake.NewClientBuilder().WithScheme(opts.Scheme)
}

func reviewAgent() *api.Agent {
	return &api.Agent{ObjectMeta: metav1.ObjectMeta{Name: "review", Namespace: "team", UID: "87a97fd0-2713-49da-9277-1645509efd25"}}
}

func TestCatalogueProjection(t *testing.T) {
	agent := reviewAgent()
	agent.Generation = 2
	agent.Spec.HarnessRef.Name = "shared"
	agent.Spec.Template.Ref = &corev1.LocalObjectReference{Name: "reviewer"}
	agent.Status = api.AgentStatus{
		ObservedGeneration: 1,
		DesiredRevision:    "next", LatestSuccessfulRevision: "prior", Warnings: []string{"warning"}, WorkloadImage: ptr.To("agent-image"),
		Conditions: []metav1.Condition{{Type: "Ready", Status: "False", Reason: "Failed", Message: "update failed", ObservedGeneration: 1, LastTransitionTime: metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}},
	}
	h := &api.Harness{ObjectMeta: metav1.ObjectMeta{Name: "shared", Namespace: "team", UID: "4476eeb0-f9c0-4747-b1be-b57798e1cbdd"}}
	h.Spec.Workload.Image = ptr.To("runtime-image")
	fast := &api.ModelConfigReference{Name: "fast"}
	h.Spec.Kagent = &api.KagentHarness{
		Memory:     &api.KagentHarnessMemory{ModelConfigRef: api.ModelConfigReference{Name: "embed", Namespace: "remote"}},
		Compaction: &api.KagentHarnessCompaction{Summarizer: &api.KagentHarnessSummarizer{ModelConfigRef: fast}},
	}
	template := &api.AgentTemplate{ObjectMeta: metav1.ObjectMeta{Name: "reviewer", Namespace: "team", UID: "787b0bc2-e9d3-497d-b0fb-8c03712c7262"}}
	template.Spec = api.AgentTemplateSpec{
		Description: "Checks code", ModelConfig: fast, SystemPrompt: "direct prompt",
		Skills: []api.AgentTemplateSkill{{Name: "go"}}, Plugins: []api.PluginBundle{{Skills: []string{"lint"}}},
		OutputSchemaFrom: &api.ConfigMapKeyReference{}, OutputSchemaStrict: true,
	}
	model := &api.ModelConfig{ObjectMeta: metav1.ObjectMeta{Name: "fast", Namespace: "team", UID: "93f442cd-966b-420e-a808-387262c423ea"}}
	model.Spec.Provider = "Ollama"
	model.Spec.Model = "small"
	model.Status.ObservedGeneration = 3
	model.Status.SecretHash = "private-hash"
	model.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: "True"}}
	rec := &recorder{}
	r := reconciler{cache: testCache(t).WithObjects(agent, h, template, model).Build(), namespace: "team", commands: rec}
	for _, key := range []agents.Key{{Kind: "Agent", Name: "review"}, {Kind: "Harness", Name: "shared"}, {Kind: "AgentTemplate", Name: "reviewer"}, {Kind: "ModelConfig", Name: "fast"}} {
		_, err := r.Reconcile(t.Context(), key)
		require.NoError(t, err)
	}
	projected := rec.template
	require.Equal(t, "Checks code", projected.Description)
	require.Equal(t, []string{"go", "lint"}, projected.Skills)
	require.Equal(t, "direct prompt", projected.SystemPrompt)
	require.True(t, projected.StructuredOutput)
	require.True(t, projected.StrictOutput)
	require.Equal(t, &agents.ModelReference{Namespace: "team", Name: "fast"}, projected.Model)
	config := rec.model
	require.Equal(t, "Ollama", config.Provider)
	require.Equal(t, "small", config.Model)
	require.Equal(t, int64(3), config.ObservedGeneration)
	require.Len(t, config.Conditions, 1)
	require.NotContains(t, fmt.Sprintf("%+v %+v", *projected, *config), "private-")
	require.Equal(t, agents.ModelReference{Namespace: "remote", Name: "embed"}, rec.harness.Models["memory"])
	require.Equal(t, agents.ModelReference{Namespace: "team", Name: "fast"}, rec.harness.Models["summarizer"])
	a := rec.agent
	require.Equal(t, int64(2), a.Generation)
	require.Equal(t, int64(1), a.ObservedGeneration)
	require.Equal(t, "reviewer", a.TemplateName)
	require.Equal(t, "next", a.DesiredRevision)
	require.Equal(t, "prior", a.LatestSuccessfulRevision)
	require.Equal(t, []string{"warning"}, a.Warnings)
	require.Equal(t, "agent-image", a.WorkloadImage)
	require.Equal(t, "runtime-image", rec.harness.WorkloadImage)
	require.Len(t, a.Conditions, 1)
	c := a.Conditions[0]
	require.Equal(t, "Ready", c.Type)
	require.Equal(t, "False", c.Status)
	require.Equal(t, "Failed", c.Reason)
	require.Equal(t, "update failed", c.Message)
	require.Equal(t, int64(1), c.ObservedGeneration)
	require.Equal(t, "2026-01-01T00:00:00Z", c.LastTransitionTime.UTC().Format(time.RFC3339))

}

func TestReadFailureDoesNotArchive(t *testing.T) {
	cause := errors.New("sensitive provider response")
	cache := testCache(t).WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return cause
		},
	}).Build()
	rec := &recorder{}
	r := reconciler{cache: cache, namespace: "team", commands: rec}
	for _, kind := range []agents.Kind{agents.AgentKind, agents.HarnessKind, agents.TemplateKind, agents.ModelKind, agents.PolicyKind, agents.LibraryKind} {
		_, err := r.Reconcile(t.Context(), agents.Key{Kind: kind, Name: "shared"})
		require.ErrorIs(t, err, cause)
		require.Contains(t, err.Error(), "read informer cache")
		require.NotContains(t, err.Error(), cause.Error())
	}
	require.Zero(t, rec.writes)
}

func TestTemplateSource(t *testing.T) {
	rec := &recorder{}
	key := agents.Key{Kind: agents.AgentKind, Name: "review"}
	obj := reviewAgent()
	obj.Spec.HarnessRef.Name = "runtime"
	run := func() error {
		r := reconciler{cache: testCache(t).WithObjects(obj).Build(), namespace: "team", commands: rec}
		_, err := r.Reconcile(t.Context(), key)
		return err
	}
	require.Error(t, run())
	obj.Spec.Template.Inline = &api.AgentTemplateSpec{SystemPrompt: "private"}
	require.NoError(t, run())
	require.Empty(t, rec.agent.TemplateName)
	require.NotContains(t, fmt.Sprintf("%+v", rec.agent), "private")
	obj.Spec.Template.Ref = &corev1.LocalObjectReference{Name: "reviewer"}
	require.Error(t, run())
	obj.Spec.Template.Inline = nil
	obj.Spec.Template.Ref.Name = ""
	require.Error(t, run())
	require.Equal(t, 1, rec.writes)
}

func TestPolicyProjection(t *testing.T) {
	p := &api.EgressPolicy{ObjectMeta: metav1.ObjectMeta{Name: "git", Namespace: "team", UID: "52085c4a-fd14-4782-b1bc-5b9aa31631cd"}}
	p.Spec.Destinations = []api.EgressDestination{
		{Origin: "https://git.example.org", Authentication: &api.EgressRule{Header: "Authorization", Prefix: ptr.To("private")}},
		{Origin: "https://*.example.org"},
	}
	rec := &recorder{}
	r := reconciler{cache: testCache(t).WithObjects(p).Build(), namespace: "team", commands: rec}
	_, err := r.Reconcile(t.Context(), agents.Key{Kind: "EgressPolicy", Name: "git"})
	require.NoError(t, err)
	require.Equal(t, []agents.Destination{
		{Origin: "https://git.example.org", Headers: []string{"Authorization"}},
		{Origin: "https://*.example.org", Headers: []string{}},
	}, rec.policy.Destinations)
}

func (r *recorder) ApplyDiscovery(_ context.Context, servers []agents.MCPServer) error {
	r.servers = servers
	r.writes++
	return nil
}
