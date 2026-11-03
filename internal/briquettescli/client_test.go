package briquettescli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	factoryapi "github.com/ember-workbench/briquettes/internal/api"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type acceptingExecutions struct{ received startRequest }

func (j *acceptingExecutions) Submit(_ context.Context, input executionapp.Request) (executionapp.Submission, error) {
	j.received = startRequest{RepositoryID: input.RepositoryID, ID: input.ID, Workflow: input.Workflow, Inputs: input.Inputs}
	return executionapp.Submission{ExecutionID: input.ID}, nil
}
func (*acceptingExecutions) Status(_ context.Context, id string) (executionmodel.Execution, error) {
	return executionmodel.Execution{ID: id, State: "completed", ExecutionResult: &executionmodel.Result{Outcome: "reported"}}, nil
}
func (*acceptingExecutions) Cancel(context.Context, string) error { return nil }
func (*acceptingExecutions) Health(context.Context) error         { return nil }

func TestConfiguredClientTransportParity(t *testing.T) {
	t.Setenv("API_SERVICE_TOKEN", "shared-secret")
	expected := startRequest{RepositoryID: "project", ID: "job", Workflow: "triage", Inputs: map[string]string{"working_branch": "feature/task", "task_title": "investigate", "issue_url": "https://trollee.example/issues/123"}}
	for _, a2a := range []bool{false, true} {
		executions := &acceptingExecutions{}
		server := httptest.NewServer(factoryapi.NewHandler(executions, factoryapi.Config{Token: "shared-secret"}))
		defer server.Close()
		client, err := newExecutionClient(server.URL, a2a)
		require.NoError(t, err)
		if client.http.Timeout <= 30*time.Second {
			t.Fatal("client cannot wait for workflow load")
		}
		submission, err := client.start(context.Background(), expected)
		if err != nil {
			t.Fatal(err)
		}
		if executions.received.Workflow != expected.Workflow || !reflect.DeepEqual(executions.received.Inputs, expected.Inputs) {
			t.Fatal(executions.received)
		}
		status, err := client.status(context.Background(), submission.ExecutionID)
		if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
			t.Fatal(status, err)
		}
	}
}

func TestRESTClientConfiguration(t *testing.T) {
	for _, base := range []string{"://bad", "ftp://example.com", "localhost:8000", "http://"} {
		_, err := newExecutionClient(base, false)
		require.Error(t, err, base)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/factory/api/executions/job", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"execution_id":"job","state":"completed","execution_result":{"outcome":"done","visits":null}}`))
	}))
	defer server.Close()
	client, err := newExecutionClient(server.URL+"/factory/", false)
	require.NoError(t, err)
	require.Equal(t, 45*time.Second, client.http.Timeout)
	status, err := client.status(context.Background(), "job")
	require.NoError(t, err)
	require.Nil(t, status.ExecutionResult.Visits)
}

func TestRESTClientResponseFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		code       int
		body, want string
	}{
		{"json error", 503, `{"error":"offline"}`, `HTTP 503: {"error":"offline"}`},
		{"text error", 502, "offline", "HTTP 502: offline"},
		{"bounded error", 503, strings.Repeat("x", 8192), "HTTP 503: " + strings.Repeat("x", 4096)},
		{"unexpected success", 201, `{}`, "unexpected HTTP status 201"},
		{"missing body", 200, "", "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := newExecutionClient(server.URL, false)
			require.NoError(t, err)
			_, err = client.status(context.Background(), "job")
			require.EqualError(t, err, tc.want)
		})
	}
}

func TestRESTClientCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := newExecutionClient(server.URL, false)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := client.status(ctx, "job"); result <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not reach server")
	}
	cancel()
	select {
	case err := <-result:
		require.True(t, errors.Is(err, context.Canceled), err)
	case <-time.After(5 * time.Second):
		t.Fatal("canceled request did not stop")
	}
}

func TestSubmitClientSendsServiceTokenForBothTransports(t *testing.T) {
	t.Setenv("API_SERVICE_TOKEN", "shared-secret")
	for _, a2a := range []bool{false, true} {
		executions := &acceptingExecutions{}
		handler := factoryapi.NewHandler(executions, factoryapi.Config{Token: "shared-secret"})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "Bearer shared-secret", r.Header.Get("Authorization"))
			handler.ServeHTTP(w, r)
		}))
		client, err := newExecutionClient(server.URL, a2a)
		require.NoError(t, err)
		_, err = client.start(context.Background(), startRequest{RepositoryID: "project", ID: "job", Workflow: "triage", Inputs: map[string]string{}})
		require.NoError(t, err)
		_, err = client.status(context.Background(), "job")
		require.NoError(t, err)
		server.Close()
	}
}
func TestSubmitClientDoesNotFollowRedirectsOrSendToOtherOrigins(t *testing.T) {
	t.Setenv("API_SERVICE_TOKEN", "shared-secret")
	foreignCalls := 0
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignCalls++
		require.Empty(t, r.Header.Get("Authorization"))
	}))
	defer foreign.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, foreign.URL, http.StatusFound) }))
	defer server.Close()
	client, err := newExecutionClient(server.URL, false)
	require.NoError(t, err)
	response, err := client.http.Get(server.URL)
	require.NoError(t, err)
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.Equal(t, 302, response.StatusCode)
	require.Zero(t, foreignCalls)
	_, err = client.http.Get(foreign.URL)
	require.Error(t, err)
	require.Zero(t, foreignCalls)
}

func TestA2AResponseBodyIsBounded(t *testing.T) {
	for _, knownLength := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if knownLength {
				w.Header().Set("Content-Length", "33554433")
			} else {
				w.(http.Flusher).Flush()
			}
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","result":{"padding":"`)
			_, _ = io.CopyN(w, zeroReader{}, 33554433)
		}))
		client, err := newExecutionClient(server.URL, true)
		require.NoError(t, err)
		_, err = client.status(context.Background(), "e1")
		require.ErrorContains(t, err, "API response exceeds 33554432 bytes")
		server.Close()
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}
