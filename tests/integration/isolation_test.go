package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func requireIsolationStack(t *testing.T) {
	t.Helper()
	if os.Getenv("FACTORY_INTEGRATION") != "1" {
		t.Skip("requires isolated mock Compose stack")
	}
}
func runtimeMounts(t *testing.T, service string) map[string]string {
	t.Helper()
	id := strings.TrimSpace(compose(t, "ps", "-q", service))
	data, err := exec.Command("docker", "inspect", id, "--format", "{{json .Mounts}}").CombinedOutput()
	require.NoError(t, err, string(data))
	var mounts []struct {
		Source, Destination string
		RW                  bool
	}
	require.NoError(t, json.Unmarshal(data, &mounts))
	result := map[string]string{}
	for _, mount := range mounts {
		if mount.RW {
			result[mount.Destination] = mount.Source
		}
	}
	return result
}
func TestHistoryAcrossIsolatedVolumes(t *testing.T) {
	requireIsolationStack(t)
	apiMounts := runtimeMounts(t, "api")
	require.NotEmpty(t, apiMounts["/artifacts"])
	for _, service := range []string{"development"} {
		mounts := runtimeMounts(t, service)
		require.NotEmpty(t, mounts["/workspaces"])
		require.NotEqual(t, apiMounts["/artifacts"], mounts["/workspaces"])
		require.Empty(t, mounts["/artifacts"])
		for _, source := range apiMounts {
			require.NotEqual(t, source, mounts["/workspaces"])
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	base := env("API_SERVICE_URL", "http://localhost:18000")
	publisher, err := factoryclient.New(base, os.Getenv(apiauth.EnvServiceToken))
	require.NoError(t, err)
	client, err := wire.NewClientWithResponses(base, wire.WithRequestEditorFn(authorizeAPIRequest))
	require.NoError(t, err)
	job := fmt.Sprintf("isolation-%d", time.Now().UnixNano())
	submitted, err := client.SubmitExecutionWithResponse(ctx, wire.ExecutionRequest{ExecutionID: &job, Repository: "project", Workflow: "report-recovery", Inputs: map[string]string{"task_title": "Capture isolation fixture"}})
	require.NoError(t, err)
	require.NotNil(t, submitted.JSON202)

	box, err := capture.OpenOutbox(t.TempDir(), 128<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	for index, size := range []int{512 << 10, 4 << 20, 4<<20 + 1, 8 << 20} {
		prefix := []byte(`{"type":"item.completed","unknown":9007199254740993,"item":{"type":"command_execution","id":"tool","command":"go test","aggregated_output":"`)
		suffix := []byte("\"}}\n")
		original := append(prefix, bytes.Repeat([]byte("x"), size-len(prefix)-len(suffix))...)
		original = append(original, suffix...)
		id := fmt.Sprintf("%s-record-%d", job, index)
		record := events.Record{EnvelopeVersion: 2, ID: id, ExecutionID: job, SessionID: "session", Source: events.SourceCodex, Format: events.CodexJSONL, FormatVersion: events.CodexVersion, CapturedAt: time.Now().UTC(), Sequence: int64(index + 1)}
		require.NoError(t, box.AppendContent(ctx, record, "application/x-ndjson", bytes.NewReader(original), int64(size)))
		sender, err := capture.NewSender(box, publisher)
		require.NoError(t, err)
		require.NoError(t, sender.Deliver(ctx))
		detail, err := client.GetSourceRecordWithResponse(ctx, job, id)
		require.NoError(t, err)
		require.NotNil(t, detail.JSON200)
		body := detail.JSON200.Record.Body
		if size <= 4<<20 {
			require.NotNil(t, body.Inline)
			require.Equal(t, original, *body.Inline)
		} else {
			require.Nil(t, body.Inline)
			require.NotNil(t, body.Artifact)
			response, err := client.DownloadArtifact(ctx, job, body.Artifact.ID)
			require.NoError(t, err)
			require.Equal(t, 200, response.StatusCode)
			downloaded, err := io.ReadAll(response.Body)
			if err := response.Body.Close(); err != nil {
				t.Fatal(err)
			}
			require.NoError(t, err)
			require.Equal(t, original, downloaded)
			sql := "SELECT count(*) FROM source_records WHERE envelope->'body'->'artifact' IS NOT NULL AND body IS NOT NULL"
			require.Equal(t, "0", strings.TrimSpace(compose(t, "exec", "-T", "api-db", "psql", "-U", "briquettes_api", "-d", "briquettes_api", "-Atc", sql)))
		}
		require.Eventually(t, func() bool {
			detail, err := client.GetSourceRecordWithResponse(ctx, job, id)
			return err == nil && detail.JSON200 != nil && detail.JSON200.Processing.Status == "processed"
		}, 30*time.Second, 100*time.Millisecond)
	}
	cursor := "0"
	page, err := client.GetExecutionEventsWithResponse(ctx, job, &wire.GetExecutionEventsParams{Cursor: &cursor, Source: stringPointer("codex"), SessionID: stringPointer("session")})
	require.NoError(t, err)
	require.NotNil(t, page.JSON200)
	require.Len(t, page.JSON200.Items, 4)
	for _, event := range page.JSON200.Items {
		require.Less(t, len(event.Payload), 65536)
		require.Contains(t, string(event.Payload), "source_record")
	}
}

// Exercise accepted state on the actual worker mount, with dispatch frozen while
// the API is available and model execution beginning only after it goes offline.
func TestReportUploadRetriesAcceptedAnswerAfterAPIOutage(t *testing.T) {
	requireIsolationStack(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	base := env("API_SERVICE_URL", "http://localhost:18000")
	job := fmt.Sprintf("report-%d", time.Now().UnixNano())
	compose(t, "stop", "development")
	t.Cleanup(func() { compose(t, "start", "api", "development") })
	request := submissionRequest{RepositoryID: "project", ID: job, Workflow: "report-recovery", Inputs: map[string]string{"task_title": "investigate accepted-report recovery"}}
	data, err := json.Marshal(request)
	require.NoError(t, err)
	response, err := apiPost(base+"/api/executions", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, response.StatusCode, string(body))
	compose(t, "stop", "api")
	compose(t, "start", "development")
	probe := `const fs=require('fs'),path=require('path');const root=path.join('/workspaces/executions',process.argv[1]);let accepted=[];function walk(dir){for(const entry of fs.readdirSync(dir,{withFileTypes:true})){const file=path.join(dir,entry.name);if(entry.isDirectory())walk(file);else if(file.includes('/accepted-reports/')&&entry.name.endsWith('.json'))accepted.push(file)}}if(fs.existsSync(root))walk(root);if(accepted.length!==1)process.exit(1);const saved=JSON.parse(fs.readFileSync(accepted[0]));if(saved.invocation.execution_id!==process.argv[1]||!saved.result.report)process.exit(2);process.stdout.write(accepted[0]);`
	var acceptedPath string
	require.Eventually(t, func() bool {
		out, err := exec.Command("docker", composeArgs("exec", "-T", "development", "node", "-e", probe, job)...).CombinedOutput()
		acceptedPath = strings.TrimSpace(string(out))
		return err == nil
	}, 30*time.Second, 100*time.Millisecond, "accepted report must be durable on the owning worker while API is offline")
	acceptedBefore := compose(t, "exec", "-T", "development", "cat", acceptedPath)
	compose(t, "start", "api")
	var status executionmodel.Execution
	require.Eventually(t, func() bool {
		response, err := apiGet(base + "/api/executions/" + job)
		if err != nil {
			return false
		}
		defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
		return json.NewDecoder(response.Body).Decode(&status) == nil && status.State == "completed"
	}, 60*time.Second, 100*time.Millisecond)
	require.NotNil(t, status.ExecutionResult)
	require.Equal(t, "completed", status.ExecutionResult.Outcome)
	require.Len(t, status.ExecutionResult.Visits, 1)
	var ref artifact.Ref
	require.NoError(t, json.Unmarshal(status.ExecutionResult.Visits[0].Result.Exports["report"], &ref))
	response, err = apiGet(base + "/api/executions/" + job + "/artifacts/" + ref.ID)
	require.NoError(t, err)
	require.Equal(t, 200, response.StatusCode)
	downloaded, err := io.ReadAll(response.Body)
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.NoError(t, err)
	require.Equal(t, "Mock investigation report from explicit task context.", string(downloaded))
	client, err := wire.NewClientWithResponses(base, wire.WithRequestEditorFn(authorizeAPIRequest))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		response, err := client.GetExecutionDetailWithResponse(ctx, job)
		return err == nil && response.JSON200 != nil && len(response.JSON200.Sessions) == 1 && response.JSON200.Processing.Pending == 0
	}, 30*time.Second, 100*time.Millisecond, "publication retry after API recovery must not create another model session")
	view, err := client.GetExecutionDetailWithResponse(ctx, job)
	require.NoError(t, err)
	require.NotNil(t, view.JSON200)
	require.Len(t, view.JSON200.Sessions, 1)
	require.Equal(t, "accepted", view.JSON200.Sessions[0].State)
	require.Equal(t, "complete", string(view.JSON200.Sessions[0].CaptureStatus))
	relative := strings.TrimPrefix(acceptedPath, "/workspaces/executions/"+job+"/development/")
	archived := latestSavedCopyRoot(t, job) + "/" + relative
	require.Equal(t, acceptedBefore, compose(t, "exec", "-T", "workspace-manager", "cat", archived))
}

func stringPointer(value string) *string { return &value }
