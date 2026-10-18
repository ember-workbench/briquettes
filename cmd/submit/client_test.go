package main

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	factoryapi "github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/execution"
)

type acceptingJobs struct{ received factoryapi.Request }

func (j *acceptingJobs) Submit(_ context.Context, input factoryapi.Request) (factoryapi.Submission, error) {
	j.received = input
	return factoryapi.Submission{JobID: input.ID, StatusURL: "/jobs/" + input.ID}, nil
}
func (*acceptingJobs) Status(_ context.Context, id string) (factoryapi.Status, error) {
	return factoryapi.Status{ID: id, State: "completed", ExecutionResult: &execution.Result{Outcome: "reported"}}, nil
}
func (*acceptingJobs) Cancel(context.Context, string) error { return nil }
func (*acceptingJobs) Health(context.Context) error         { return nil }

func TestConfiguredClientTransportParity(t *testing.T) {
	expected := factoryapi.Request{ID: "job", Workflow: "triage", Inputs: map[string]string{"repository": "https://github.com/example/project.git", "base_branch": "feature/base", "working_branch": "feature/task", "task": "investigate", "issue_url": "https://trollee.example/issues/123"}}
	for _, a2a := range []bool{false, true} {
		jobs := &acceptingJobs{}
		server := httptest.NewServer(factoryapi.NewHandler(jobs, factoryapi.Config{}))
		defer server.Close()
		client := newJobClient(server.URL, a2a)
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
