package main

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

type acceptingJobs struct{ received contracts.Job }

func (j *acceptingJobs) Submit(_ context.Context, input contracts.Job) (contracts.Submission, error) {
	j.received = input
	return contracts.Submission{JobID: input.ID, StatusURL: "/jobs/" + input.ID}, nil
}
func (*acceptingJobs) Status(_ context.Context, id string) (contracts.JobStatus, error) {
	return contracts.JobStatus{ID: id, State: "completed", ExecutionResult: &contracts.ExecutionResult{Outcome: "reported"}}, nil
}
func (*acceptingJobs) Cancel(context.Context, string) error { return nil }
func (*acceptingJobs) Health(context.Context) error         { return nil }

func TestConfiguredClientTransportParity(t *testing.T) {
	expected := contracts.Job{ID: "job", Repository: "https://github.com/example/project.git", BaseBranch: "feature/base", Workflow: "triage", Inputs: map[string]string{"task": "investigate", "issue_url": "https://trollee.example/issues/123"}}
	for _, a2a := range []bool{false, true} {
		jobs := &acceptingJobs{}
		server := httptest.NewServer(api.NewHandler(jobs, api.Config{}))
		defer server.Close()
		client := newJobClient(server.URL, a2a)
		if client.http.Timeout <= 30*time.Second {
			t.Fatal("client cannot wait for workflow load")
		}
		submission, err := client.submit(context.Background(), expected)
		if err != nil {
			t.Fatal(err)
		}
		if jobs.received.Repository != expected.Repository || jobs.received.BaseBranch != expected.BaseBranch || jobs.received.Workflow != expected.Workflow || !reflect.DeepEqual(jobs.received.Inputs, expected.Inputs) {
			t.Fatal(jobs.received)
		}
		status, err := client.status(context.Background(), submission.JobID)
		if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
			t.Fatal(status, err)
		}
	}
}
