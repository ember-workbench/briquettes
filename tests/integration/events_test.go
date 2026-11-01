package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"

	"github.com/ember-workbench/briquettes/internal/events"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func queueDuringAPIOutage(t *testing.T, executionID string, afterStop func()) []string {
	t.Helper()
	compose(t, "stop", "api")
	t.Cleanup(func() { compose(t, "start", "api") })
	// Resume CI only after intake is offline, so the next session exercises the outbox.
	afterStop()
	script := `const fs=require('fs'),path=require('path');const dir=path.join('/workspaces/executions',process.argv[1],'development','history-outbox','pending');const records=fs.readdirSync(dir).filter(n=>n.endsWith('.json')||n.endsWith('.bundle')).map(n=>JSON.parse(fs.readFileSync(n.endsWith('.bundle')?path.join(dir,n,'record.json'):path.join(dir,n)))).filter(r=>r.execution_id===process.argv[1]);if(!records.some(r=>r.format==='session.started'))process.exit(1);process.stdout.write(JSON.stringify(records.map(r=>r.id)));`
	var ids []string
	require.Eventually(t, func() bool {
		data, err := exec.Command("docker", composeArgs("exec", "-T", "development", "node", "-e", script, executionID)...).CombinedOutput()
		return err == nil && json.Unmarshal(data, &ids) == nil && len(ids) > 0
	}, 60*time.Second, 250*time.Millisecond, "new session records must remain queued while API is stopped")
	compose(t, "start", "api")
	require.Eventually(t, func() bool {
		response, err := apiGet(env("API_SERVICE_URL", "http://localhost:18000") + "/api/health")
		if err != nil {
			return false
		}
		defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
		return response.StatusCode == 200
	}, 20*time.Second, 200*time.Millisecond)
	return ids
}

func verifyCapturedHistory(t *testing.T, ctx context.Context, baseURL, executionID string, queuedIDs []string, temporalClient client.Client) {
	t.Helper()
	browserClient, err := wire.NewClientWithResponses(baseURL, wire.WithRequestEditorFn(authorizeAPIRequest))
	require.NoError(t, err)
	var view *wire.ExecutionDetail
	require.Eventually(t, func() bool {
		response, err := browserClient.GetExecutionDetailWithResponse(ctx, executionID)
		if err != nil || response.JSON200 == nil {
			return false
		}
		view = response.JSON200
		return view.Execution.State == "completed" && view.ObservationStatus == "complete" && view.Processing.Pending == 0 && len(view.Sessions) >= 2
	}, 60*time.Second, 250*time.Millisecond, "stored history must catch up after API restart")
	require.Equal(t, "project", *view.Execution.Repository)
	require.NotEmpty(t, view.Execution.PlanID)
	require.NotEmpty(t, view.Visits)
	require.Zero(t, view.Processing.Failed)
	for _, session := range view.Sessions {
		require.Equal(t, "mock", session.Model.Backend)
		require.Equal(t, "unknown", string(session.Model.SelectionPolicy))
		require.False(t, session.Usage.Known)
		require.Equal(t, "complete", string(session.CaptureStatus))
		require.Equal(t, "accepted", session.State)
	}
	visits := make(map[string]wire.StepVisit, len(view.Visits))
	for _, visit := range view.Visits {
		require.NotEmpty(t, visit.ID)
		visits[visit.ID] = visit
	}
	attempts := make(map[string]wire.ActivityAttempt, len(view.Attempts))
	for _, attempt := range view.Attempts {
		attempts[attempt.ID] = attempt
	}
	for _, session := range view.Sessions {
		require.NotNil(t, session.AttemptID)
		attempt, ok := attempts[*session.AttemptID]
		require.True(t, ok, "every captured session must have an attempt summary")
		require.True(t, attempt.WorkerObserved)
		require.NotNil(t, session.VisitID)
		visit, ok := visits[*session.VisitID]
		require.True(t, ok, "every captured session must belong to an application visit")
		require.Contains(t, []string{"agent.implement", "agent.review"}, visit.Operation)
		require.Equal(t, session.VisitID, attempt.VisitID)
	}
	retried := false
	for _, attempt := range view.Attempts {
		if attempt.Attempt == 2 && attempt.Operation != nil && *attempt.Operation == "git.push" {
			retried = true
		}
	}
	require.True(t, retried, "push retry must be a distinct activity attempt")
	for _, id := range queuedIDs {
		response, err := browserClient.GetSourceRecordWithResponse(ctx, executionID, id)
		require.NoError(t, err)
		require.Equal(t, 200, response.StatusCode())
		require.Equal(t, id, response.JSON200.Record.ID)
		require.NotContains(t, string(response.Body), "temporal")
		require.NotNil(t, response.JSON200.Record.VisitID)
		_, ok := visits[*response.JSON200.Record.VisitID]
		require.True(t, ok, "original records must retain the same persisted application visit")
	}
	// Engine originals remain retained for backend collection but cannot be
	// inspected through the browser source endpoint.
	description, err := temporalClient.DescribeWorkflowExecution(ctx, executionID, "")
	require.NoError(t, err)
	recordID := events.TemporalRecordID(env("TEMPORAL_NAMESPACE", "default"), executionID, description.GetWorkflowExecutionInfo().GetExecution().GetRunId(), 1)
	blockedSource, err := browserClient.GetSourceRecordWithResponse(ctx, executionID, recordID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, blockedSource.StatusCode())
	engineSource := "temporal"
	blockedEvents, err := browserClient.GetExecutionEventsWithResponse(ctx, executionID, &wire.GetExecutionEventsParams{Source: &engineSource})
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, blockedEvents.StatusCode())
	var all []wire.Event
	cursor := "0"
	for {
		page, err := browserClient.GetExecutionEventsWithResponse(ctx, executionID, &wire.GetExecutionEventsParams{Cursor: &cursor})
		require.NoError(t, err)
		require.NotNil(t, page.JSON200)
		all = append(all, page.JSON200.Items...)
		if page.JSON200.NextCursor == cursor || len(page.JSON200.Items) == 0 {
			break
		}
		cursor = page.JSON200.NextCursor
	}
	require.NotEmpty(t, all)
	for _, event := range all {
		require.Contains(t, []string{"worker", "codex", "claude"}, event.Source)
		require.NotEqual(t, "output.chunk", event.Type)
		require.NotEqual(t, "streams.completed", event.Type)
		require.NotNil(t, event.VisitID)
		_, ok := visits[*event.VisitID]
		require.True(t, ok, "output must refer to a persisted application visit")
	}
	completedOperations := map[string]bool{}
	for _, attempt := range view.Attempts {
		if attempt.State != "completed" || attempt.Operation == nil {
			continue
		}
		require.NotNil(t, attempt.VisitID)
		visit, ok := visits[*attempt.VisitID]
		require.True(t, ok, "operation attempts must belong to application visits")
		require.Equal(t, visit.Operation, *attempt.Operation)
		completedOperations[*attempt.Operation] = true
	}
	for _, operation := range []string{"github.ci.inspect", "github.pr.create", "git.push"} {
		require.True(t, completedOperations[operation], "completed step %s must survive API restart", operation)
	}
	require.GreaterOrEqual(t, len(all), 2, "replay must have an output after the resume cursor")
	streamCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	response, err := browserClient.StreamExecutionEvents(streamCtx, executionID, &wire.StreamExecutionEventsParams{LastEventID: &all[0].Cursor})
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	require.Equal(t, 200, response.StatusCode)
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 131072)
	found, snapshot := false, false
	frameType := ""
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			frameType = strings.TrimPrefix(line, "event: ")
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := []byte(strings.TrimPrefix(line, "data: "))
		switch frameType {
		case "execution-state":
			var state wire.ExecutionDetail
			require.NoError(t, json.Unmarshal(data, &state))
			require.Equal(t, executionID, state.Execution.ExecutionID)
			require.Equal(t, "completed", state.Execution.State)
			snapshot = true
		case "agent-output":
			require.True(t, snapshot, "reconnection must publish fresh state before replaying output")
			var event wire.Event
			require.NoError(t, json.Unmarshal(data, &event))
			require.Equal(t, all[1].Cursor, event.Cursor)
			found = true
		}
		if found {
			break
		}
	}
	require.NoError(t, scanner.Err())
	require.True(t, found, "SSE must replay committed output after the resume cursor")
	logs := compose(t, "logs", "--no-color", "--no-log-prefix", "development")
	require.Contains(t, logs, `"msg":"process output"`)
	require.Contains(t, logs, `"stream":"stdout"`)
	require.Contains(t, logs, `"session_id":`)
	require.NotContains(t, logs, `"format":"output.chunk"`)
}
