package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
)

type recordCollector struct {
	records []events.Record
	fail    bool
}

func (c *recordCollector) Append(_ context.Context, r events.Record) error {
	if c.fail {
		return ErrCapacity
	}
	c.records = append(c.records, r)
	return nil
}
func (c *recordCollector) AppendContent(ctx context.Context, r events.Record, _ string, source io.Reader, size int64) error {
	data, err := io.ReadAll(io.LimitReader(source, size+1))
	if err != nil {
		return err
	}
	r.Body = events.InlineBody(data)
	return c.Append(ctx, r)
}
func TestSessionKeepsOnlySemanticHistory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(filepath.Join(root, "outbox"), 64<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	factory := NewFactory(box, events.Model{Backend: "codex", CLIVersion: "0.162.1", SelectionPolicy: "explicit", RequestedModel: "test-model"}, nil)
	prompt := string(bytes.Repeat([]byte("prompt"), 900000))
	session, err := factory.Begin(ctx, SessionInput{Correlation: events.Correlation{ExecutionID: "job", WorkerID: "worker"}, Directory: root, Prompt: prompt, Schema: json.RawMessage(`{}`), Context: json.RawMessage(`{"unknown":9007199254740993}`)})
	require.NoError(t, err)
	raw := append([]byte(`{"type":"future","unknown":9007199254740993,"tool_output":"`), bytes.Repeat([]byte("x"), 8<<20)...)
	raw = append(raw, []byte("\"}\nmalformed\n{\"type\":\"partial\"}")...)
	for offset := 0; offset < len(raw); {
		end := min(offset+7777, len(raw))
		session.Output("stdout", raw[offset:end])
		offset = end
	}
	session.Output("stderr", []byte("diagnostic"))
	code := 0
	session.ProcessExited(&code, nil)
	session.Response([]byte(`{"summary":"accepted"}`))
	session.Accept(nil)
	session.Finish()
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	var original []byte
	foundContext := false
	formats := map[string]int{}
	for _, r := range records {
		formats[r.Format]++
		require.NotEqual(t, "output.chunk", r.Format)
		require.NotEqual(t, "streams.completed", r.Format)
		var body []byte
		reader, staged, err := box.OpenBody(ctx, r.ID)
		require.NoError(t, err)
		if staged {
			body, err = io.ReadAll(reader)
			require.NoError(t, err)
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
		} else {
			body = *r.Body.Inline
		}
		if r.Format == events.CodexJSONL {
			original = append(original, body...)
		}
		if r.Format == events.SessionContext {
			var supplied struct {
				Prompt string `json:"prompt"`
			}
			require.NoError(t, json.Unmarshal(body, &supplied))
			require.Equal(t, prompt, supplied.Prompt)
			foundContext = true
		}
	}
	require.True(t, foundContext)
	require.Equal(t, raw, original)
	require.Equal(t, 1, formats[events.ProcessExited])
	require.Equal(t, 1, formats[events.ResponseAccepted])
	require.Equal(t, 1, formats[events.SessionFinished])
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, entry := range entries {
		require.Equal(t, "outbox", entry.Name())
	}
}
func TestSessionFailsBeforeLaunchAndReportsRecoveredCaptureGaps(t *testing.T) {
	records := &recordCollector{fail: true}
	factory := NewFactory(records, events.Model{Backend: "mock"}, nil)
	input := SessionInput{Correlation: events.Correlation{ExecutionID: "job"}, Directory: t.TempDir(), Prompt: "task", Schema: json.RawMessage(`{}`)}
	_, err := factory.Begin(context.Background(), input)
	require.ErrorIs(t, err, ErrCapacity)
	records.fail = false
	session, err := factory.Begin(context.Background(), input)
	require.NoError(t, err)
	records.fail = true
	session.Output("stdout", []byte("lost\n"))
	records.fail = false
	session.Output("stdout", []byte("retained\n"))
	session.ProcessExited(nil, context.Canceled)
	session.Accept(errors.New("invalid"))
	session.Finish()
	found := false
	for _, r := range records.records {
		if r.Format == events.CaptureDegraded {
			found = true
			require.Contains(t, string(*r.Body.Inline), "first_missing_sequence")
		}
	}
	require.True(t, found)
	var end events.SessionEnd
	require.NoError(t, json.Unmarshal(*records.records[len(records.records)-1].Body.Inline, &end))
	require.False(t, end.CaptureComplete)
}
func TestSessionFlushesAfterActivityCancellation(t *testing.T) {
	records := &recordCollector{}
	ctx, cancel := context.WithCancel(context.Background())
	session, err := NewFactory(records, events.Model{Backend: "mock"}, nil).Begin(ctx, SessionInput{Correlation: events.Correlation{ExecutionID: "job"}, Directory: t.TempDir(), Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	cancel()
	session.Output("stdout", []byte("partial"))
	session.ProcessExited(nil, ctx.Err())
	session.Finish()
	var end events.SessionEnd
	require.NoError(t, json.Unmarshal(*records.records[len(records.records)-1].Body.Inline, &end))
	require.True(t, end.CaptureComplete)
}
func TestOversizedFrameResumesAtNextLine(t *testing.T) {
	records := &recordCollector{}
	root := t.TempDir()
	session, err := NewFactory(records, events.Model{Backend: "mock"}, nil).Begin(context.Background(), SessionInput{Correlation: events.Correlation{ExecutionID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	chunk := bytes.Repeat([]byte("x"), 1<<20)
	for range 66 {
		session.Output("stdout", chunk)
		files, _ := filepath.Glob(filepath.Join(root, ".line-*"))
		for _, f := range files {
			info, err := os.Stat(f)
			require.NoError(t, err)
			require.LessOrEqual(t, info.Size(), int64(64<<20))
		}
	}
	session.Output("stdout", []byte("\n{\"type\":\"valid\"}\n"))
	session.ProcessExited(nil, nil)
	session.Finish()
	var frames int
	var gap bool
	for _, r := range records.records {
		if r.Format == events.CodexJSONL {
			frames++
			require.Equal(t, "{\"type\":\"valid\"}\n", string(*r.Body.Inline))
		}
		if r.Format == events.CaptureDegraded {
			gap = true
		}
	}
	require.Equal(t, 1, frames)
	require.True(t, gap)
}

func TestContainerOutputDuringDeliveryFailure(t *testing.T) {
	root := t.TempDir()
	box, err := OpenOutbox(filepath.Join(root, "outbox"), 1<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	session, err := NewFactory(box, events.Model{Backend: "mock"}, nil).Begin(context.Background(), SessionInput{Correlation: events.Correlation{ExecutionID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	box.capacity = box.used
	briquettes, err := harness.New(harness.Config{Backend: "mock", MockResponse: func(harness.Request) (string, error) {
		return `{"code":"completed","summary":"mock","report":"details"}`, nil
	}})
	require.NoError(t, err)
	var output bytes.Buffer
	response, err := briquettes.Run(context.Background(), harness.Request{Repo: root, Stdout: &output, Observer: session})
	require.NoError(t, err)
	require.Contains(t, response, "report")
	require.Contains(t, output.String(), "thread.started")
	session.Response([]byte(response))
	session.Accept(nil)
	session.Finish()
	require.True(t, session.degraded)
}

func TestSessionRecordsFrozenRuntimeWithoutMutatingFactory(t *testing.T) {
	records := &recordCollector{}
	factory := NewFactory(records, events.Model{Backend: "codex", CLIVersion: "0.162.1", SelectionPolicy: "explicit", RequestedModel: "legacy"}, nil)
	runtime := &agentconfig.Runtime{Harness: "codex", Model: "frozen", ReasoningEffort: "high", Provider: agentconfig.Provider{URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}
	for _, r := range []*agentconfig.Runtime{runtime, nil} {
		session, err := factory.Begin(context.Background(), SessionInput{Runtime: r, Directory: t.TempDir(), Schema: json.RawMessage(`{}`)})
		require.NoError(t, err)
		session.ProcessExited(nil, nil)
		session.Finish()
	}
	var models []events.Model
	for _, record := range records.records {
		if record.Format == "session.started" {
			var started events.SessionStart
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &started))
			models = append(models, started.Model)
		}
	}
	require.Len(t, models, 2)
	require.Equal(t, "frozen", models[0].RequestedModel)
	require.Equal(t, "high", models[0].ReasoningEffort)
	require.Equal(t, "https://gateway.example", models[0].Provider)
	require.Equal(t, "0.162.1", models[0].CLIVersion)
	require.Equal(t, "legacy", models[1].RequestedModel)
	require.Empty(t, models[1].ReasoningEffort)
}

func TestSessionUsesEachActivityHarnessForNativeHistory(t *testing.T) {
	records := &recordCollector{}
	versions := map[string]string{"codex": "0.162.1", "claude": "2.1.287"}
	factory := NewFactory(records, events.Model{Backend: "codex", CLIVersion: "0.162.1"}, versions)
	versions["claude"] = "changed-after-construction"
	session, err := factory.Begin(context.Background(), SessionInput{
		Runtime:   &agentconfig.Runtime{Harness: "claude", Model: "review-model"},
		Directory: t.TempDir(), Schema: json.RawMessage(`{}`),
	})
	require.NoError(t, err)
	session.Output("stdout", []byte("{\"type\":\"system\",\"subtype\":\"init\"}\n"))
	session.ProcessExited(nil, nil)
	session.Finish()
	var started events.SessionStart
	require.NoError(t, json.Unmarshal(*records.records[0].Body.Inline, &started))
	require.Equal(t, "claude", started.Model.Backend)
	require.Equal(t, "2.1.287", started.Model.CLIVersion)
	foundNative := false
	for _, record := range records.records {
		if record.Format == "claude.stream-json" {
			foundNative = true
			require.Equal(t, "2.1.287", record.FormatVersion)
			require.Equal(t, "claude", record.Source)
		}
	}
	require.True(t, foundNative, "Claude output must be attributed to the Claude protocol")
}
