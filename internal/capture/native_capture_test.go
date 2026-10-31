package capture

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
)

func TestNativeCaptureLabelsAndPreservesOriginal(t *testing.T) {
	for _, tc := range []struct {
		backend, version, format string
	}{
		{backend: "codex", version: "0.162.1", format: "codex.exec.jsonl"},
		{backend: "claude", version: "2.1.287", format: "claude.stream-json"},
	} {
		t.Run(tc.backend, func(t *testing.T) {
			records := &recordCollector{}
			session, err := NewFactory(records, events.Model{Backend: tc.backend, CLIVersion: tc.version}, nil).Begin(context.Background(), SessionInput{Correlation: events.Correlation{ExecutionID: "job"}, Directory: t.TempDir()})
			require.NoError(t, err)
			raw := []byte("{\"type\":\"assistant\",\"extra\":9007199254740993}\n")
			session.Output("stdout", raw[:11])
			session.Output("stdout", raw[11:])
			code := 0
			session.ProcessExited(&code, nil)
			session.Finish()
			found := false
			for _, record := range records.records {
				if record.Stream != "stdout" {
					continue
				}
				found = true
				require.Equal(t, tc.backend, record.Source)
				require.Equal(t, tc.format, record.Format)
				require.Equal(t, tc.version, record.FormatVersion)
				require.Equal(t, raw, *record.Body.Inline)
				require.NoError(t, record.Validate())
			}
			require.True(t, found)
		})
	}
}
