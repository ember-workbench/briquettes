package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	historypb "go.temporal.io/api/history/v1"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/orchestrator"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

// Run against an isolated compose.mock.yaml stack, never a live repository.
func TestFactoryMockRecovery(t *testing.T) {
	if os.Getenv("FACTORY_INTEGRATION") != "1" {
		t.Skip("requires isolated mock Compose stack")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	api := env("FACTORY_URL", "http://localhost:18000")
	id := fmt.Sprintf("recovery-%d", time.Now().UnixNano())
	job := contracts.Job{ID: id, Repository: "https://github.com/example/project.git", BaseBranch: "main", Workflow: "software-change", Inputs: map[string]string{"task": fixtureTask}}
	data, err := json.Marshal(job)
	require.NoError(t, err)
	response, err := http.Post(api+"/jobs", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	require.Equal(t, http.StatusAccepted, response.StatusCode, string(body))
	var status contracts.JobStatus
	restarted := false
	originalWorkspace := "/workspaces/jobs/" + id + "/coder/workspace"
	for ctx.Err() == nil {
		response, err = http.Get(api + "/jobs/" + id)
		require.NoError(t, err)
		err = json.NewDecoder(response.Body).Decode(&status)
		response.Body.Close()
		require.NoError(t, err)
		if !restarted && status.ExecutionProgress != nil && status.ExecutionProgress.Step == "checks" {
			compose(t, "exec", "-T", "coder", "sh", "-c", "printf preserved > "+originalWorkspace+"/recovery-marker")
			compose(t, "restart", "coder")
			require.Equal(t, "preserved", compose(t, "exec", "-T", "coder", "cat", originalWorkspace+"/recovery-marker"))
			restarted = true
		}
		if status.State != "running" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	require.NoError(t, ctx.Err(), "last status: %+v", status)
	require.True(t, restarted, "must observe pending CI and restart the worker")
	require.Equal(t, "completed", status.State, "%+v", status)
	require.NotNil(t, status.ExecutionResult)
	require.Equal(t, "approved", status.ExecutionResult.Outcome)
	implementations := 0
	var prURLs []string
	var candidate contracts.CandidateRef
	for _, visit := range status.ExecutionResult.History {
		if visit.Invocation.StepID == "pull-request" {
			var u string
			require.NoError(t, json.Unmarshal(visit.Result.Exports["url"], &u))
			prURLs = append(prURLs, u)
		}
		if visit.Invocation.StepID == "checks" {
			var report contracts.CICheckReport
			require.NoError(t, json.Unmarshal(visit.Result.Exports["checks"], &report))
			require.Equal(t, candidate.Commit, report.CandidateCommit)
		}
		if visit.Invocation.StepID == "implement" {
			implementations++
		}
		if visit.Invocation.StepID == "implement" {
			require.NoError(t, json.Unmarshal(visit.Result.Exports["candidate"], &candidate))
		}
	}
	require.Equal(t, 2, implementations)
	require.Len(t, prURLs, 2)
	require.Equal(t, prURLs[0], prURLs[1])
	require.Equal(t, candidate.Commit, trim(compose(t, "exec", "-T", "coder", "git", "--git-dir=/fixtures/repository.git", "rev-parse", "refs/heads/factory/"+id)))
	require.Contains(t, compose(t, "exec", "-T", "coder", "sh", "-c", "cd "+originalWorkspace+" && go test ./..."), "ok")
	// The remote rejects the first push. Temporal retries only push, not implement.
	require.Equal(t, "rejected-once", trim(compose(t, "exec", "-T", "coder", "cat", "/fixtures/rejected-"+id)))
	temporalClient, err := client.Dial(client.Options{HostPort: env("TEMPORAL_ADDRESS", "localhost:17233"), Namespace: env("TEMPORAL_NAMESPACE", "default")})
	require.NoError(t, err)
	defer temporalClient.Close()
	replay(t, ctx, temporalClient, id)
	// A2A uses the same catalog and another workflow with the same coder worker.
	message := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"message/send","params":{"message":{"messageId":%q,"role":"user","parts":[{"kind":"text","text":"Investigate the supplied issue"}]},"metadata":{"factory":{"repository":"https://github.com/example/project.git","base_branch":"main","workflow":"platform-triage","inputs":{"task":"Investigate the supplied issue","issue_url":"https://trollee.example/issues/123"}}}}}`, id)
	response, err = http.Post(api+"/a2a", "application/json", bytes.NewBufferString(message))
	require.NoError(t, err)
	var rpc struct {
		Result struct {
			ID string `json:"id"`
		}
		Error json.RawMessage
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&rpc))
	response.Body.Close()
	require.Empty(t, rpc.Error)
	require.NotEmpty(t, rpc.Result.ID)
	run := temporalClient.GetWorkflow(ctx, rpc.Result.ID, "")
	var report contracts.ExecutionResult
	require.NoError(t, run.Get(ctx, &report))
	require.Equal(t, "reported", report.Outcome)
	replay(t, ctx, temporalClient, rpc.Result.ID)
}

func replay(t *testing.T, ctx context.Context, c client.Client, id string) {
	t.Helper()
	iterator := c.GetWorkflowHistory(ctx, id, "", false, 0)
	// Replayer accepts the complete persisted history, including activity retries.
	history := &historypb.History{}
	for iterator.HasNext() {
		event, err := iterator.Next()
		require.NoError(t, err)
		history.Events = append(history.Events, event)
	}
	replayer := worker.NewWorkflowReplayer()
	replayer.RegisterWorkflowWithOptions(orchestrator.Workflow, workflow.RegisterOptions{Name: contracts.WorkflowName})
	require.NoError(t, replayer.ReplayWorkflowHistory(nil, history))
}
func compose(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", composeArgs(args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}
func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
func trim(s string) string { return strings.TrimSpace(s) }

func TestContainerReplacementStopsChildren(t *testing.T) {
	if os.Getenv("FACTORY_INTEGRATION") != "1" {
		t.Skip("requires isolated mock Compose stack")
	}
	// This probe uses the same container and filesystem-lock primitive as the
	// worker. Harness tests separately verify graceful subprocess cancellation.
	script := `flock /workspaces/container-probe.lock sh -c 'touch /workspaces/probe-started; while :; do echo alive >> /workspaces/probe-heartbeats; sleep 0.1; done'`
	done := make(chan error, 1)
	args := composeArgs("exec", "-T", "coder", "sh", "-c", script)
	go func() { done <- exec.Command("docker", args...).Run() }()
	require.Eventually(t, func() bool {
		return exec.Command("docker", composeArgs("exec", "-T", "coder", "test", "-f", "/workspaces/probe-started")...).Run() == nil
	}, 10*time.Second, 100*time.Millisecond)
	compose(t, "kill", "-s", "SIGKILL", "coder")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("child transport survived container termination")
	}
	compose(t, "start", "coder")
	before := compose(t, "exec", "-T", "coder", "wc", "-l", "/workspaces/probe-heartbeats")
	time.Sleep(300 * time.Millisecond)
	require.Equal(t, before, compose(t, "exec", "-T", "coder", "wc", "-l", "/workspaces/probe-heartbeats"), "old child must stop writing")
	require.Equal(t, "acquired", compose(t, "exec", "-T", "coder", "flock", "-n", "/workspaces/container-probe.lock", "printf", "acquired"))
}

func composeArgs(args ...string) []string {
	base := []string{"compose", "-p", env("FACTORY_COMPOSE_PROJECT", "briquettes-test")}
	files := strings.Fields(env("FACTORY_COMPOSE_FILES", "../../compose.yaml ../../compose.mock.yaml"))
	for _, file := range files {
		base = append(base, "-f", file)
	}
	return append(base, args...)
}

const fixtureTask = "Implement Slugify(text string) string in slugify.go according to the README."
