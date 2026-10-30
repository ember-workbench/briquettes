package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func queueDuringAPIOutage(t *testing.T, executionID string) []string {
	t.Helper()
	compose(t, "stop", "api")
	t.Cleanup(func() { compose(t, "start", "api") })
	script := `const fs=require('fs'),path=require('path');const dir='/workspaces/history-outbox/coder/pending';const records=fs.readdirSync(dir).filter(n=>n.endsWith('.json')||n.endsWith('.bundle')).map(n=>JSON.parse(fs.readFileSync(n.endsWith('.bundle')?path.join(dir,n,'record.json'):path.join(dir,n)))).filter(r=>r.execution_id===process.argv[1]);if(!records.some(r=>r.format==='session.started'))process.exit(1);process.stdout.write(JSON.stringify(records.map(r=>r.id)));`
	var ids []string
	require.Eventually(t, func() bool {
		data, err := exec.Command("docker", composeArgs("exec", "-T", "coder", "node", "-e", script, executionID)...).CombinedOutput()
		return err == nil && json.Unmarshal(data, &ids) == nil && len(ids) > 0
	}, 60*time.Second, 250*time.Millisecond, "new session records must remain queued while API is stopped")
	compose(t, "start", "api")
	require.Eventually(t, func() bool {
		response, err := apiGet(env("API_SERVICE_URL", "http://localhost:18000") + "/api/health")
		if err != nil {
			return false
		}
		defer response.Body.Close()
		return response.StatusCode == 200
	}, 20*time.Second, 200*time.Millisecond)
	return ids
}

func verifyCapturedHistory(t *testing.T, ctx context.Context, baseURL, executionID string, queuedIDs []string) {
	t.Helper()
	client, err := wire.NewClientWithResponses(baseURL, wire.WithRequestEditorFn(authorizeAPIRequest))
	require.NoError(t, err)
	var view *wire.ExecutionDetail
	require.Eventually(t, func() bool {
		response, err := client.GetExecutionDetailWithResponse(ctx, executionID)
		if err != nil || response.JSON200 == nil {
			return false
		}
		view = response.JSON200
		return view.Execution.State == "completed" && len(view.TemporalExecutions) > 0 && view.TemporalExecutions[0].CollectionStatus == "complete" && view.Processing.Pending == 0 && len(view.Sessions) >= 2
	}, 60*time.Second, 250*time.Millisecond, "stored history must catch up after API restart")
	require.Equal(t, "project", *view.Execution.Repository)
	require.NotNil(t, view.Execution.AcceptedSnapshot)
	require.Zero(t, view.Processing.Failed)
	for _, session := range view.Sessions {
		require.Equal(t, "mock", session.Model.Backend)
		require.Equal(t, "unknown", string(session.Model.SelectionPolicy))
		require.False(t, session.Usage.Known)
		require.True(t, session.CaptureComplete)
		require.Equal(t, "accepted", session.State)
	}
	attempts := make(map[string]wire.ActivityAttempt, len(view.Attempts))
	for _, attempt := range view.Attempts {
		attempts[attempt.Id] = attempt
	}
	for _, session := range view.Sessions {
		require.NotNil(t, session.AttemptId)
		attempt, ok := attempts[*session.AttemptId]
		require.True(t, ok, "every captured session must have an attempt summary")
		require.True(t, attempt.WorkerObserved)
	}
	retried := false
	for _, attempt := range view.Attempts {
		if attempt.Attempt == 2 {
			retried = true
		}
	}
	require.True(t, retried, "push retry must be a distinct activity attempt")
	for _, id := range queuedIDs {
		response, err := client.GetSourceRecordWithResponse(ctx, executionID, id)
		require.NoError(t, err)
		require.Equal(t, 200, response.StatusCode())
		require.Equal(t, id, response.JSON200.Record.Id)
	}
	var all []wire.Event
	cursor := "0"
	for {
		page, err := client.GetExecutionEventsWithResponse(ctx, executionID, &wire.GetExecutionEventsParams{Cursor: &cursor})
		require.NoError(t, err)
		require.NotNil(t, page.JSON200)
		all = append(all, page.JSON200.Items...)
		if page.JSON200.NextCursor == cursor || len(page.JSON200.Items) == 0 {
			break
		}
		cursor = page.JSON200.NextCursor
	}
	require.NotEmpty(t, all)
	ci, pr, git := false, false, false
	for _, event := range all {
		require.NotEqual(t, "output.chunk", event.Type)
		require.NotEqual(t, "streams.completed", event.Type)
		if event.Source == "temporal" && event.Type == "activity.completed" {
			body := string(event.Payload)
			ci = ci || strings.Contains(body, "InspectGitHubCIV1")
			pr = pr || strings.Contains(body, "CreateGitHubPRV1")
			git = git || strings.Contains(body, "PushCandidateV1")
		}
	}
	require.True(t, ci && pr && git, "typed CI, PR and Git observations must be in the stored timeline")
	streamCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	response, err := client.StreamExecutionEvents(streamCtx, executionID, &wire.StreamExecutionEventsParams{LastEventID: &all[0].Cursor})
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 200, response.StatusCode)
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 131072)
	found := false
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), "data: ") {
			var event wire.Event
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &event))
			require.Equal(t, all[1].Cursor, event.Cursor)
			found = true
			break
		}
	}
	require.True(t, found, "SSE must replay the committed event after the resume cursor")
	logs := compose(t, "logs", "--no-color", "--no-log-prefix", "coder")
	require.Contains(t, logs, `"msg":"process output"`)
	require.Contains(t, logs, `"stream":"stdout"`)
	require.Contains(t, logs, `"session_id":`)
	require.NotContains(t, logs, `"format":"output.chunk"`)
}
