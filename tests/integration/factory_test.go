package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/converter"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Run against an isolated compose.mock.yaml stack, never a live repository.
func TestFactorySharedWorkspaceAndPublicationRecovery(t *testing.T) {
	if os.Getenv("FACTORY_INTEGRATION") != "1" {
		t.Skip("requires isolated mock Compose stack")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	api := env("API_SERVICE_URL", "http://localhost:18000")
	id := fmt.Sprintf("recovery-%d", time.Now().UnixNano())
	job := submissionRequest{RepositoryID: "project", ID: id, Workflow: "software-change", Inputs: map[string]string{"working_branch": "factory/" + id, "task_title": "Implement Slugify", "task_description": fixtureTask}}
	data, err := json.Marshal(job)
	require.NoError(t, err)
	// Workflow triggers are public even while worker history intake is authenticated.
	response, err := apiHTTPClient.Post(api+"/api/executions", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	require.Equal(t, http.StatusAccepted, response.StatusCode, string(body))
	var accepted submissionAcceptance
	require.NoError(t, json.Unmarshal(body, &accepted))
	require.NotEmpty(t, accepted.PlanID)
	repeated, err := apiHTTPClient.Post(api+"/api/executions", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	var recovered submissionAcceptance
	require.NoError(t, json.NewDecoder(repeated.Body).Decode(&recovered))
	repeated.Body.Close()
	require.Equal(t, http.StatusAccepted, repeated.StatusCode)
	require.Equal(t, accepted, recovered, "duplicate submission reuses the saved plan/run")

	var status executionmodel.Execution
	observedWait := false
	originalWorkspace := ""
	var queuedRecordIDs []string
	for ctx.Err() == nil {
		response, err = apiGet(api + "/api/executions/" + id)
		require.NoError(t, err)
		err = json.NewDecoder(response.Body).Decode(&status)
		response.Body.Close()
		require.NoError(t, err)
		if !observedWait && status.ExecutionProgress != nil && status.ExecutionProgress.Step == "checks" {
			originalWorkspace = visitWorkspace(t, "workspace-manager", workspace.ID{ExecutionID: id, Group: "development", Name: "working"})
			require.Contains(t, compose(t, "exec", "-T", "workspace-manager", "cat", originalWorkspace+"/go.mod"), "module")
			queuedRecordIDs = queueDuringAPIOutage(t, id)
			observedWait = true
		}
		if status.State != "running" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	require.NoError(t, ctx.Err(), "last status: %+v", status)
	require.True(t, observedWait, "must observe pending CI while retaining the shared workspace")
	require.Equal(t, "completed", status.State, "%+v", status)
	require.Equal(t, accepted.PlanID, status.PlanID)
	require.NotNil(t, status.ExecutionResult)
	require.Equal(t, "approved", status.ExecutionResult.Outcome)
	implementations := 0
	var prURLs []string
	var candidate codevisit.CandidateRef
	for _, visit := range status.ExecutionResult.Visits {
		if visit.Invocation.StepID == "pull-request" {
			var u string
			require.NoError(t, json.Unmarshal(visit.Result.Exports["url"], &u))
			prURLs = append(prURLs, u)
		}
		if visit.Invocation.StepID == "checks" {
			var report githubci.CheckReport
			require.NoError(t, json.Unmarshal(visit.Result.Exports["checks"], &report))
			require.Equal(t, candidate.Commit, report.CandidateCommit)
		}
		if visit.Invocation.StepID == "implement" {
			implementations++
		}
		if visit.Invocation.StepID == "push" {
			require.NoError(t, json.Unmarshal(visit.Result.Exports["candidate"], &candidate))
		}
	}
	require.Equal(t, 2, implementations)
	require.Len(t, prURLs, 2)
	require.Equal(t, prURLs[0], prURLs[1])
	require.Equal(t, candidate.Commit, trim(compose(t, "exec", "-T", "development", "git", "--git-dir=/fixtures/repository.git", "rev-parse", "refs/heads/factory/"+id)))
	gitArgs := []string{"exec", "-T", "development", "git", "--git-dir=/fixtures/repository.git"}
	gitOutput := func(args ...string) string {
		return trim(compose(t, append(append([]string{}, gitArgs...), args...)...))
	}
	require.Equal(t, "fix: implement slugify requirements\n\nSummary:\nImplemented the fixture task", gitOutput("show", "-s", "--format=%B", candidate.Commit))
	require.Equal(t, "2", gitOutput("rev-list", "--count", "main.."+candidate.Commit), "review approval must not add an implicit commit")
	prData := compose(t, "exec", "-T", "github", "node", "-e", `const fs=require('fs');const file='/mock-state/pr-'+Buffer.from(process.argv[1]).toString('base64url')+'.json';process.stdout.write(fs.readFileSync(file,'utf8'));`, "factory/"+id)
	var pr struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	require.NoError(t, json.Unmarshal([]byte(prData), &pr))
	require.Equal(t, "Implement Slugify", pr.Title)
	require.Equal(t, "Implemented the fixture task", pr.Body)
	finalWorkspace := visitWorkspace(t, "workspace-manager", workspace.ID{ExecutionID: id, Group: "development", Name: "working"})
	require.NotEqual(t, originalWorkspace, finalWorkspace, "each completed step has its own saved directory copy")
	require.Equal(t, compose(t, "exec", "-T", "workspace-manager", "cat", originalWorkspace+"/go.mod"), compose(t, "exec", "-T", "workspace-manager", "cat", finalWorkspace+"/go.mod"))
	require.Contains(t, compose(t, "exec", "-T", "workspace-manager", "sh", "-c", "cd "+finalWorkspace+" && go test ./..."), "ok")
	// The remote rejects the first push. Temporal retries only push, not implement.
	require.Equal(t, "rejected-once", trim(compose(t, "exec", "-T", "development", "cat", "/fixtures/rejected-"+id)))
	temporalClient, err := client.Dial(client.Options{HostPort: env("TEMPORAL_ADDRESS", "localhost:17233"), Namespace: env("TEMPORAL_NAMESPACE", "default")})
	require.NoError(t, err)
	defer temporalClient.Close()
	replay(t, ctx, temporalClient, id)
	verifyCapturedHistory(t, ctx, api, id, queuedRecordIDs, temporalClient)
	// A2A submits the same coding workflow with a separate job and branch.
	message := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"message/send","params":{"message":{"messageId":%q,"role":"user","parts":[{"kind":"text","text":%q}]},"metadata":{"factory":{"repository":"project","workflow":"software-change","inputs":{"working_branch":%q,"task_title":%q}}}}}`, id+"-a2a", fixtureTask, "factory/"+id+"-a2a", fixtureTask)
	response, err = apiPost(api+"/api/a2a", "application/json", bytes.NewBufferString(message))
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
	var result executionmodel.Result
	require.NoError(t, run.Get(ctx, &result))
	require.Equal(t, "approved", result.Outcome)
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
	host, err := newTestOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	replayer.RegisterWorkflowWithOptions(host.Workflow, workflow.RegisterOptions{Name: orchestrator.WorkflowName})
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
	args := composeArgs("exec", "-T", "development", "sh", "-c", script)
	go func() { done <- exec.Command("docker", args...).Run() }()
	require.Eventually(t, func() bool {
		return exec.Command("docker", composeArgs("exec", "-T", "development", "test", "-f", "/workspaces/probe-started")...).Run() == nil
	}, 10*time.Second, 100*time.Millisecond)
	compose(t, "kill", "-s", "SIGKILL", "development")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("child transport survived container termination")
	}
	compose(t, "start", "development")
	before := compose(t, "exec", "-T", "development", "wc", "-l", "/workspaces/probe-heartbeats")
	time.Sleep(300 * time.Millisecond)
	require.Equal(t, before, compose(t, "exec", "-T", "development", "wc", "-l", "/workspaces/probe-heartbeats"), "old child must stop writing")
	require.Equal(t, "acquired", compose(t, "exec", "-T", "development", "flock", "-n", "/workspaces/container-probe.lock", "printf", "acquired"))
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

// Resolve the named directory and verify its persisted full identity.
func visitWorkspace(t *testing.T, service string, id workspace.ID) string {
	t.Helper()
	encoded, err := json.Marshal(id)
	require.NoError(t, err)
	script := `const fs=require("fs"),path=require("path");const expected=JSON.parse(process.argv[1]);const dir=path.join(process.argv[2],"workspaces",expected.name);const saved=JSON.parse(fs.readFileSync(path.join(dir,"identity.json")));if(!Object.keys(expected).every(key=>saved[key]===expected[key]))throw Error("workspace identity mismatch");process.stdout.write(path.join(dir,"workspace"));`
	return trim(compose(t, "exec", "-T", service, "node", "-e", script, string(encoded), latestSavedCopyRoot(t, id.ExecutionID)))
}

// Select a successful Save from Temporal history, never filesystem timestamps or
// an incomplete manager directory left by a failed transfer.
func latestSavedCopyRoot(t *testing.T, executionID string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	connection, err := client.DialContext(ctx, client.Options{HostPort: env("TEMPORAL_ADDRESS", "localhost:17233"), Namespace: env("TEMPORAL_NAMESPACE", "default")})
	require.NoError(t, err)
	defer connection.Close()
	history := connection.GetWorkflowHistory(ctx, executionID, "", false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	saves := map[int64]bool{}
	var latest workspaceflow.CopyRef
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.GetActivityType().GetName() == workspaceflow.SaveActivity {
			saves[event.EventId] = true
		}
		if completed := event.GetActivityTaskCompletedEventAttributes(); completed != nil && saves[completed.ScheduledEventId] {
			require.NoError(t, converter.GetDefaultDataConverter().FromPayloads(completed.Result, &latest))
		}
	}
	require.Equal(t, executionID, latest.ExecutionID, "workflow must have a completed workspace Save")
	return filepath.ToSlash(filepath.Join("/workspace-store/executions", latest.ExecutionID, latest.Group, "copies", latest.RunID, latest.StepID, strconv.Itoa(latest.Visit)))
}
