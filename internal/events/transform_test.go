package events

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPinnedCodexEventsNormalizeWithoutLosingProviderData(t *testing.T) {
	file, err := os.Open("testdata/codex-0.162.1.jsonl")
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
	want := [][]string{{"thread.started"}, {"turn.started"}, {"command.started"}, {"command.completed"}, {"files.completed"}, {"tool.completed"}, {"message.completed"}, {"turn.completed", "usage.reported"}, {"turn.failed"}, {"error"}}
	scanner := bufio.NewScanner(file)
	index := 0
	for scanner.Scan() {
		raw := append([]byte(nil), scanner.Bytes()...)
		result, err := (CodexTransformer{}).Transform(context.Background(), Record{Format: "codex.exec.jsonl", FormatVersion: "0.162.1"}, raw)
		require.NoError(t, err)
		types := []string{}
		for _, event := range result.Events {
			types = append(types, event.Type)
		}
		require.Equal(t, want[index], types)
		if index == 5 {
			require.Contains(t, string(result.Events[0].Payload), "9007199254740993")
		}
		if index == 7 {
			var usage UsageReport
			require.NoError(t, json.Unmarshal(result.Events[1].Payload, &usage))
			require.Equal(t, int64(100), *usage.Usage.InputTokens)
			require.Equal(t, int64(10), *usage.Usage.CacheWriteInputTokens)
			require.Equal(t, int64(5), *usage.Usage.ReasoningOutputTokens)
			require.True(t, usage.Usage.Known)
			require.True(t, usage.Usage.Complete)
		}
		index++
	}
	require.NoError(t, scanner.Err())
	require.Len(t, want, index)
}

func TestUnknownAndMalformedCodexRecordsHaveDifferentProcessingOutcomes(t *testing.T) {
	transformer := CodexTransformer{}
	record := Record{Format: "codex.exec.jsonl", FormatVersion: "0.162.1"}
	_, err := transformer.Transform(context.Background(), record, []byte(`{"type":"future.event","secret-free-original":"retained"}`))
	require.ErrorIs(t, err, ErrUnsupported)
	_, err = transformer.Transform(context.Background(), record, []byte(`{"type":`))
	require.ErrorIs(t, err, ErrInvalid)
	_, err = transformer.Transform(context.Background(), record, []byte(`{"type":"item.completed","item":{"id":"future","type":"future.item"}}`))
	require.ErrorIs(t, err, ErrUnsupported)
	_, err = transformer.Transform(context.Background(), record, []byte(`{"type":"turn.completed","usage":{"input_tokens":-1}}`))
	require.ErrorIs(t, err, ErrInvalid)
	record.FormatVersion = "future"
	_, err = transformer.Transform(context.Background(), record, []byte(`{"type":"turn.started"}`))
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestSessionUsageUsesLatestTotalPerScopeAndPreservesModelProvenance(t *testing.T) {
	reducer := NewSessionReducer(Correlation{ExecutionID: "job", SessionID: "session"})
	event := func(kind, payload string) {
		require.NoError(t, reducer.Apply(Event{Type: kind, Payload: json.RawMessage(payload)}))
	}
	event("session.started", `{"model":{"backend":"codex","cli_version":"0.162.1","selection_policy":"explicit","requested_model":"requested","reported_model":"reported","reported_source":"captured-evidence"}}`)
	event("usage.reported", `{"scope":"turn","usage":{"known":true,"complete":true,"input_tokens":100,"cached_input_tokens":40,"output_tokens":20}}`)
	event("usage.reported", `{"scope":"turn","usage":{"known":true,"complete":true,"input_tokens":120,"cached_input_tokens":50,"output_tokens":25}}`)
	event("response.accepted", `{"accepted":true}`)
	event("session.finished", `{"capture_complete":true}`)
	result := reducer.Session()
	require.Equal(t, int64(120), *result.Usage.InputTokens)
	require.Equal(t, int64(25), *result.Usage.OutputTokens)
	require.Equal(t, "requested", result.Model.RequestedModel)
	require.Equal(t, "reported", result.Model.ReportedModel)
	require.True(t, result.CaptureComplete)
	require.Equal(t, "accepted", result.State)
	unknown := NewSessionReducer(Correlation{ExecutionID: "job", SessionID: "another"}).Session()
	require.False(t, unknown.Usage.Known)
	require.Nil(t, unknown.Usage.InputTokens)
	require.Empty(t, unknown.Model.ReportedModel)
}
