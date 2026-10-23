package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	factoryapi "github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/stretchr/testify/require"
)

type acceptingJobs struct{ received factoryapi.Request }

func (j *acceptingJobs) Submit(_ context.Context, input factoryapi.Request) (factoryapi.Submission, error) {
	j.received = input
	return factoryapi.Submission{JobID: input.ID, StatusURL: "/api/jobs/" + input.ID}, nil
}
func (*acceptingJobs) Status(_ context.Context, id string) (factoryapi.Status, error) {
	return factoryapi.Status{ID: id, State: "completed", ExecutionResult: &execution.Result{Outcome: "reported"}}, nil
}
func (*acceptingJobs) Cancel(context.Context, string) error { return nil }
func (*acceptingJobs) Health(context.Context) error         { return nil }

func TestConfiguredClientTransportParity(t *testing.T) {
	t.Setenv("API_SERVICE_TOKEN", "shared-secret")
	expected := factoryapi.Request{ID: "job", Workflow: "triage", Inputs: map[string]string{"repository": "https://github.com/example/project.git", "base_branch": "feature/base", "working_branch": "feature/task", "task": "investigate", "issue_url": "https://trollee.example/issues/123"}}
	for _, a2a := range []bool{false, true} {
		jobs := &acceptingJobs{}
		server := httptest.NewServer(factoryapi.NewHandler(jobs, factoryapi.Config{Token: "shared-secret"}))
		defer server.Close()
		client, err := newJobClient(server.URL, a2a)
		require.NoError(t, err)
		if client.http.Timeout <= 30*time.Second {
			t.Fatal("client cannot wait for workflow load")
		}
		submission, err := client.submit(context.Background(), expected)
		if err != nil {
			t.Fatal(err)
		}
		if jobs.received.Workflow != expected.Workflow || !reflect.DeepEqual(jobs.received.Inputs, expected.Inputs) {
			t.Fatal(jobs.received)
		}
		status, err := client.status(context.Background(), submission.JobID)
		if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
			t.Fatal(status, err)
		}
	}
}

func TestRESTClientConfiguration(t *testing.T) {
	for _, base := range []string{"://bad", "ftp://example.com", "localhost:8000", "http://"} {
		_, err := newJobClient(base, false)
		require.Error(t, err, base)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/factory/api/jobs/job", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"job_id":"job","state":"completed","execution_result":{"outcome":"done","history":null}}`))
	}))
	defer server.Close()
	client, err := newJobClient(server.URL+"/factory/", false)
	require.NoError(t, err)
	require.Equal(t, 45*time.Second, client.http.Timeout)
	status, err := client.status(context.Background(), "job")
	require.NoError(t, err)
	require.Nil(t, status.ExecutionResult.History)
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
			client, err := newJobClient(server.URL, false)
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
	client, err := newJobClient(server.URL, false)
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
		jobs := &acceptingJobs{}
		handler := factoryapi.NewHandler(jobs, factoryapi.Config{Token: "shared-secret"})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "Bearer shared-secret", r.Header.Get("Authorization"))
			handler.ServeHTTP(w, r)
		}))
		client, err := newJobClient(server.URL, a2a)
		require.NoError(t, err)
		_, err = client.submit(context.Background(), factoryapi.Request{ID: "job", Workflow: "triage", Inputs: map[string]string{}})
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
	client, err := newJobClient(server.URL, false)
	require.NoError(t, err)
	response, err := client.http.Get(server.URL)
	require.NoError(t, err)
	response.Body.Close()
	require.Equal(t, 302, response.StatusCode)
	require.Zero(t, foreignCalls)
	_, err = client.http.Get(foreign.URL)
	require.Error(t, err)
	require.Zero(t, foreignCalls)
}
