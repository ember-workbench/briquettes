package capture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
)

type recordCollector struct {
	records []history.Record
	fail    bool
}

func (c *recordCollector) Append(_ context.Context, r history.Record) error {
	if c.fail {
		return ErrCapacity
	}
	c.records = append(c.records, r)
	return nil
}

func TestSessionRetainsOriginalStreamsLongLinesAndSuppliedContext(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	records := &recordCollector{}
	factory := NewFactory(records, store, history.Model{Backend: "codex", CLIVersion: "0.162.1", SelectionPolicy: "explicit", RequestedModel: "test-model"}, NewMirror(&stdout, &stderr))
	prompt := string(bytes.Repeat([]byte("exact supplied instructions\n"), 20000))
	session, err := factory.Begin(ctx, SessionInput{Correlation: history.Correlation{JobID: "job", WorkerID: "implementer"}, Directory: root, Prompt: prompt, Schema: json.RawMessage(`{"type":"object"}`), Context: json.RawMessage(`{"candidate":{"commit":"abc"}}`)})
	require.NoError(t, err)
	raw := append([]byte("{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"id\":\"item\",\"text\":\""), bytes.Repeat([]byte("x"), 300000)...)
	raw = append(raw, []byte("🦊\"}}\n{\"type\":\"turn.started\"}")...)
	errOutput := []byte{'d', 'i', 'a', 'g', 0, 255, '\n'}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for offset := 0; offset < len(raw); {
			end := min(offset+7777, len(raw))
			session.Output("stdout", raw[offset:end])
			offset = end
		}
	}()
	go func() { defer wg.Done(); session.Output("stderr", errOutput) }()
	wg.Wait()
	code := 0
	session.ProcessExited(&code, nil)
	session.Response([]byte(`{"summary":"accepted"}`))
	session.Accept(nil)
	session.Finish()
	var observedOut, observedErr, semantic []byte
	var contextRecord history.Record
	var exitPosition, latestOutput int
	var lastSequence int64
	for i, record := range records.records {
		require.Greater(t, record.Sequence, lastSequence)
		lastSequence = record.Sequence
		require.NotEmpty(t, record.SessionID)
		switch record.Format {
		case "session.context":
			contextRecord = record
		case "output.chunk":
			latestOutput = i
			if record.Stream == "stdout" {
				observedOut = append(observedOut, (*record.Body.Inline)...)
			} else {
				observedErr = append(observedErr, (*record.Body.Inline)...)
			}
		case "codex.exec.jsonl":
			semantic = append(semantic, readCapturedBody(t, store, record)...)
		case "process.exited":
			exitPosition = i
		case "streams.completed":
			var streams struct {
				Stdout artifact.Ref `json:"stdout"`
				Stderr artifact.Ref `json:"stderr"`
			}
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &streams))
			for _, pair := range []struct {
				ref  artifact.Ref
				want []byte
			}{{streams.Stdout, raw}, {streams.Stderr, errOutput}} {
				reader, err := store.Open(ctx, "job", pair.ref)
				require.NoError(t, err)
				actual, err := io.ReadAll(reader)
				require.NoError(t, err)
				require.NoError(t, reader.Close())
				require.Equal(t, pair.want, actual)
			}
		}
	}
	require.Equal(t, raw, observedOut)
	require.Equal(t, errOutput, observedErr)
	require.Equal(t, raw, semantic)
	require.Greater(t, exitPosition, latestOutput)
	var supplied struct {
		Prompt string `json:"prompt"`
	}
	require.NoError(t, json.Unmarshal(readCapturedBody(t, store, contextRecord), &supplied))
	require.Equal(t, prompt, supplied.Prompt)
	require.NotNil(t, contextRecord.Body.Artifact)
	logged := mirrorContents(t, stdout.Bytes(), contextRecord.ID)
	require.Equal(t, readCapturedBody(t, store, contextRecord), logged)
	var mirroredOutput []byte
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	for decoder.More() {
		var entry struct {
			Format string `json:"format"`
			Data   []byte `json:"data"`
		}
		require.NoError(t, decoder.Decode(&entry))
		if entry.Format == "output.chunk" {
			mirroredOutput = append(mirroredOutput, entry.Data...)
		}
	}
	require.Equal(t, raw, mirroredOutput)
	last := records.records[len(records.records)-1]
	require.Equal(t, "session.finished", last.Format)
	var end history.SessionEnd
	require.NoError(t, json.Unmarshal(*last.Body.Inline, &end))
	require.True(t, end.CaptureComplete)
}

func TestSessionFailsBeforeLaunchAndReportsRecoveredCaptureGaps(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	require.NoError(t, err)
	records := &recordCollector{fail: true}
	var output bytes.Buffer
	factory := NewFactory(records, store, history.Model{Backend: "mock", SelectionPolicy: "unknown"}, NewMirror(&output, &output))
	_, err = factory.Begin(context.Background(), SessionInput{Correlation: history.Correlation{JobID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, ErrCapacity)
	records.fail = false
	session, err := factory.Begin(context.Background(), SessionInput{Correlation: history.Correlation{JobID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	records.fail = true
	session.Output("stdout", []byte("lost centrally\n"))
	records.fail = false
	session.Output("stdout", []byte("retained\n"))
	canceled := context.Canceled
	session.ProcessExited(nil, canceled)
	session.Accept(errors.New("invalid response"))
	session.Finish()
	found := false
	for _, record := range records.records {
		if record.Format == "capture.degraded" {
			found = true
			require.Contains(t, string(*record.Body.Inline), "first_missing_sequence")
		}
	}
	require.True(t, found)
	var end history.SessionEnd
	require.NoError(t, json.Unmarshal(*records.records[len(records.records)-1].Body.Inline, &end))
	require.False(t, end.CaptureComplete)
	require.Contains(t, output.String(), "data")
}

func readCapturedBody(t *testing.T, store *artifact.Store, record history.Record) []byte {
	t.Helper()
	if record.Body.Inline != nil {
		return *record.Body.Inline
	}
	r, err := store.Open(context.Background(), record.JobID, *record.Body.Artifact)
	require.NoError(t, err)
	defer r.Close()
	data, err := io.ReadAll(r)
	require.NoError(t, err)
	return data
}

func mirrorContents(t *testing.T, data []byte, recordID string) []byte {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	var result []byte
	for decoder.More() {
		var entry struct {
			RecordID string `json:"record_id"`
			Data     []byte `json:"data"`
		}
		require.NoError(t, decoder.Decode(&entry))
		if entry.RecordID == recordID {
			result = append(result, entry.Data...)
		}
	}
	return result
}

func TestSessionMirrorsLargeFinalResponseWhenArtifactPersistenceFails(t *testing.T) {
	root := t.TempDir()
	artifactRoot := filepath.Join(root, "artifacts")
	store, err := artifact.New(artifactRoot)
	require.NoError(t, err)
	records := &recordCollector{}
	var output bytes.Buffer
	factory := NewFactory(records, store, history.Model{Backend: "mock", SelectionPolicy: "unknown"}, NewMirror(&output, &output))
	session, err := factory.Begin(context.Background(), SessionInput{Correlation: history.Correlation{JobID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(artifactRoot, "job"), nil, 0600))
	response := bytes.Repeat([]byte("large final answer"), 20000)
	session.Response(response)
	session.Finish()
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	var mirrored []byte
	for decoder.More() {
		var entry struct {
			Format string `json:"format"`
			Data   []byte `json:"data"`
		}
		require.NoError(t, decoder.Decode(&entry))
		if entry.Format == "response.received" {
			mirrored = append(mirrored, entry.Data...)
		}
	}
	require.True(t, bytes.Equal(response, mirrored), "large final response was not mirrored exactly")
}

func TestSessionFlushesAfterActivityCancellation(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	records := &recordCollector{}
	factory := NewFactory(records, store, history.Model{Backend: "mock", SelectionPolicy: "unknown"}, NewMirror(io.Discard, io.Discard))
	session, err := factory.Begin(ctx, SessionInput{Correlation: history.Correlation{JobID: "job"}, Directory: root, Prompt: "task", Schema: json.RawMessage(`{}`)})
	require.NoError(t, err)
	cancel()
	session.Output("stdout", []byte("incomplete last line"))
	session.ProcessExited(nil, ctx.Err())
	session.Finish()
	var exit history.ProcessExit
	found := false
	for _, record := range records.records {
		if record.Format == "process.exited" {
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &exit))
			found = true
		}
	}
	require.True(t, found)
	require.True(t, exit.Canceled)
	var end history.SessionEnd
	require.NoError(t, json.Unmarshal(*records.records[len(records.records)-1].Body.Inline, &end))
	require.True(t, end.CaptureComplete)
}

func TestConcurrentSessionsKeepIndependentSequencesAndLogIdentity(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	require.NoError(t, err)
	box, err := OpenOutbox(filepath.Join(root, "outbox"), 1048576)
	require.NoError(t, err)
	defer box.Close()
	var output bytes.Buffer
	factory := NewFactory(box, store, history.Model{Backend: "mock", SelectionPolicy: "unknown"}, NewMirror(&output, &output))
	done := make(chan error, 2)
	for _, step := range []string{"first", "second"} {
		go func() {
			session, err := factory.Begin(context.Background(), SessionInput{Correlation: history.Correlation{JobID: "job", StepID: step}, Directory: root, Prompt: step, Schema: json.RawMessage(`{}`)})
			if err != nil {
				done <- err
				return
			}
			for range 10 {
				session.Output("stdout", []byte("{\"type\":\"turn.started\"}\n"))
			}
			code := 0
			session.ProcessExited(&code, nil)
			session.Accept(nil)
			session.Finish()
			done <- nil
		}()
	}
	for range 2 {
		require.NoError(t, <-done)
	}
	records, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	sequences := map[string]int64{}
	steps := map[string]string{}
	for _, record := range records {
		require.Greater(t, record.Sequence, sequences[record.SessionID])
		sequences[record.SessionID] = record.Sequence
		steps[record.SessionID] = record.StepID
	}
	require.Len(t, sequences, 2)
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	for decoder.More() {
		var entry struct {
			SessionID string `json:"session_id"`
			StepID    string `json:"step_id"`
		}
		require.NoError(t, decoder.Decode(&entry))
		require.Equal(t, steps[entry.SessionID], entry.StepID)
	}
}
