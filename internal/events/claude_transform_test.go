package events

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeCanonicalMessagesToolsAndAuthoritativeUsage(t *testing.T) {
	file, err := os.Open("testdata/claude-2.1.287.jsonl")
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
	scan := bufio.NewScanner(file)
	transformer := ClaudeTransformer{}
	record := Record{Format: "claude.stream-json", FormatVersion: "2.1.287"}
	var events []Event
	for scan.Scan() {
		result, err := transformer.Transform(context.Background(), record, scan.Bytes())
		require.NoError(t, err)
		events = append(events, result.Events...)
	}
	require.NoError(t, scan.Err())
	require.Len(t, events, 8)
	require.Equal(t, "thread.started", events[0].Type)
	require.Equal(t, "reasoning.completed", events[1].Type)
	require.JSONEq(t, `{"item":{"id":"a1:1","text":"Reading file"}}`, string(events[2].Payload))
	require.Equal(t, "tool.started", events[3].Type)
	require.Contains(t, string(events[3].Payload), "9007199254740993")
	require.JSONEq(t, `{"item":{"id":"call1","output":"package main","is_error":false,"status":"completed"}}`, string(events[4].Payload))
	require.Equal(t, "tool.completed", events[4].Type)
	require.Equal(t, "turn.completed", events[6].Type)
	require.Equal(t, "usage.reported", events[7].Type)
	var usage UsageReport
	require.NoError(t, json.Unmarshal(events[7].Payload, &usage))
	require.Equal(t, "session", usage.Scope)
	require.Equal(t, int64(250), *usage.Usage.InputTokens)
	require.Equal(t, int64(10), *usage.Usage.OutputTokens)
	require.Equal(t, int64(40), *usage.Usage.CachedInputTokens)
	require.Equal(t, int64(5), *usage.Usage.CacheWriteInputTokens)
	require.Nil(t, usage.Usage.ReasoningOutputTokens)
	require.True(t, usage.Usage.Complete)
}

func TestClaudeMalformedUnknownAndErrors(t *testing.T) {
	transformer := ClaudeTransformer{}
	record := Record{Format: "claude.stream-json", FormatVersion: "2.1.287"}
	for _, tc := range []struct {
		raw  string
		want error
	}{
		{`{"type":`, ErrInvalid}, {`{"type":"future"}`, ErrUnsupported},
		{`{"type":"assistant","uuid":"a","message":{"content":[{"type":"tool_use","name":"Read","input":{}}]}}`, ErrInvalid},
		{`{"type":"assistant","message":{"content":[{"type":"text","text":"no identity"}]}}`, ErrInvalid},
		{`{"type":"result","is_error":false,"usage":{"input_tokens":-1}}`, ErrInvalid},
		{`{"type":"result","usage":{}}`, ErrInvalid},
	} {
		_, err := transformer.Transform(context.Background(), record, []byte(tc.raw))
		require.ErrorIs(t, err, tc.want, tc.raw)
	}
	result, err := transformer.Transform(context.Background(), record, []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c","is_error":true,"content":[{"type":"text","text":"denied"}]}]}}`))
	require.NoError(t, err)
	require.Contains(t, string(result.Events[0].Payload), `"is_error":true`)
	result, err = transformer.Transform(context.Background(), record, []byte(`{"type":"result","is_error":true,"errors":["denied"],"usage":{"input_tokens":2}}`))
	require.NoError(t, err)
	require.Equal(t, "turn.failed", result.Events[0].Type)
	require.JSONEq(t, `{"message":"denied"}`, string(result.Events[0].Payload))
	var usage UsageReport
	require.NoError(t, json.Unmarshal(result.Events[1].Payload, &usage))
	require.False(t, usage.Usage.Complete)
	require.Nil(t, usage.Usage.OutputTokens)
	record.FormatVersion = "future"
	_, err = transformer.Transform(context.Background(), record, []byte(`{"type":"system","subtype":"init"}`))
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestClaudeRecognizesThinkingTokenProgressWithoutInventingUsage(t *testing.T) {
	// Minimized from the real Claude 2.1.287 review stream. These are frequent
	// estimates; authoritative session counters arrive in the terminal result.
	record := Record{Format: "claude.stream-json", FormatVersion: "2.1.287"}
	result, err := (ClaudeTransformer{}).Transform(context.Background(), record, []byte(`{"type":"system","subtype":"thinking_tokens","estimated_tokens":10,"estimated_tokens_delta":1,"session_id":"session","uuid":"progress"}`))
	require.NoError(t, err)
	require.Empty(t, result.Events)
	require.Nil(t, result.Projection.Session)
	_, err = (ClaudeTransformer{}).Transform(context.Background(), record, []byte(`{"type":"system","subtype":"future_system_event"}`))
	require.ErrorIs(t, err, ErrUnsupported, "unknown system records must remain visible as unsupported")
}
