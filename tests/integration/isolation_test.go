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

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/workspace"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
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
	for _, service := range []string{"coder", "reviewer"} {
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
	base := env("FACTORY_URL", "http://localhost:18000")
	publisher, err := factoryclient.New(base, "synthetic-ingestion")
	require.NoError(t, err)
	client, err := wire.NewClientWithResponses(base)
	require.NoError(t, err)
	job := fmt.Sprintf("isolation-%d", time.Now().UnixNano())
	box, err := capture.OpenOutbox(t.TempDir(), 128<<20)
	require.NoError(t, err)
	defer box.Close()
	for index, size := range []int{512 << 10, 4 << 20, 4<<20 + 1, 8 << 20} {
		prefix := []byte(`{"type":"item.completed","unknown":9007199254740993,"item":{"type":"command_execution","id":"tool","output":"`)
		suffix := []byte("\"}}\n")
		original := append(prefix, bytes.Repeat([]byte("x"), size-len(prefix)-len(suffix))...)
		original = append(original, suffix...)
		id := fmt.Sprintf("%s-record-%d", job, index)
		record := history.Record{EnvelopeVersion: 1, ID: id, Correlation: history.Correlation{JobID: job, SessionID: "session"}, Source: history.SourceCodex, Format: history.CodexJSONL, FormatVersion: history.CodexVersion, CapturedAt: time.Now().UTC(), Sequence: int64(index + 1)}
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
			response, err := client.DownloadArtifact(ctx, job, body.Artifact.Id)
			require.NoError(t, err)
			require.Equal(t, 200, response.StatusCode)
			downloaded, err := io.ReadAll(response.Body)
			response.Body.Close()
			require.NoError(t, err)
			require.Equal(t, original, downloaded)
			sql := fmt.Sprintf("SELECT count(*) FROM source_records WHERE job_id='%s' AND id='%s' AND body IS NOT NULL", job, id)
			require.Equal(t, "0", strings.TrimSpace(compose(t, "exec", "-T", "history-db", "psql", "-U", "factory", "-d", "factory", "-Atc", sql)))
		}
		require.Eventually(t, func() bool {
			detail, err := client.GetSourceRecordWithResponse(ctx, job, id)
			return err == nil && detail.JSON200 != nil && detail.JSON200.Processing.Status == "processed"
		}, 30*time.Second, 100*time.Millisecond)
	}
	cursor := "0"
	page, err := client.GetJobEventsWithResponse(ctx, job, &wire.GetJobEventsParams{Cursor: &cursor})
	require.NoError(t, err)
	require.NotNil(t, page.JSON200)
	require.Len(t, page.JSON200.Items, 4)
	for _, event := range page.JSON200.Items {
		require.Less(t, len(event.Payload), 65536)
		require.Contains(t, string(event.Payload), "source_record")
	}
}

type countingHarness struct {
	briquettes *harness.Briquettes
	calls  int
}

func (h *countingHarness) Run(ctx context.Context, r harness.Request) (string, error) {
	h.calls++
	return h.briquettes.Run(ctx, r)
}

type lostReportReply struct {
	publisher *factoryclient.Client
	lose      bool
}

func (p *lostReportReply) Put(ctx context.Context, job, media string, r io.Reader) (artifact.Ref, error) {
	ref, err := p.publisher.Put(ctx, job, media, r)
	if err == nil && p.lose {
		p.lose = false
		return artifact.Ref{}, fmt.Errorf("lost upload response")
	}
	return ref, err
}
func TestReportUploadRecoveryAcrossRestart(t *testing.T) {
	requireIsolationStack(t)
	ctx := context.Background()
	base := env("FACTORY_URL", "http://localhost:18000")
	publisher, err := factoryclient.New(base, "synthetic-ingestion")
	require.NoError(t, err)
	root := t.TempDir()
	manager, err := workspace.New(root, "coder")
	require.NoError(t, err)
	receipts, err := artifact.New(root + "/receipts")
	require.NoError(t, err)
	briquettes, err := harness.New(harness.Config{Backend: "mock"})
	require.NoError(t, err)
	counting := &countingHarness{briquettes: briquettes}
	remote := &lostReportReply{publisher: publisher, lose: true}
	activities := &agent.Activities{Workspaces: manager, Receipts: receipts, Publisher: remote, Harness: counting}
	input := agent.ReportInput{Invocation: execution.Invocation{JobID: fmt.Sprintf("report-%d", time.Now().UnixNano()), StepID: "report", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "test"}, AgentContext: agent.AgentContext{ResultContract: "report", Task: "investigate"}}
	_, err = activities.Report(ctx, input)
	require.ErrorContains(t, err, "lost upload")
	require.Equal(t, 1, counting.calls)
	compose(t, "restart", "api")
	require.Eventually(t, func() bool {
		response, err := http.Get(base + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == 200
	}, 30*time.Second, 100*time.Millisecond)
	manager, err = workspace.New(root, "coder")
	require.NoError(t, err)
	activities = &agent.Activities{Workspaces: manager, Receipts: receipts, Publisher: publisher, Harness: counting}
	result, err := activities.Report(ctx, input)
	require.NoError(t, err)
	require.Equal(t, 1, counting.calls)
	response, err := http.Get(base + "/jobs/" + input.JobID + "/artifacts/" + result.Report.ID)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 200, response.StatusCode)
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, "Mock investigation report from explicit task context.", string(data))
}
