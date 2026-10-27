package capture

import (
	"context"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestClaudeCaptureLabelsAndPreservesOriginal(t *testing.T) {
	records := &recordCollector{}
	session, err := NewFactory(records, history.Model{Backend: "claude", CLIVersion: "2.1.287"}).Begin(context.Background(), SessionInput{Correlation: history.Correlation{RunID: "job"}, Directory: t.TempDir()})
	require.NoError(t, err)
	raw := []byte("{\"type\":\"assistant\",\"extra\":9007199254740993}\n")
	session.Output("stdout", raw[:11])
	session.Output("stdout", raw[11:])
	code := 0
	session.ProcessExited(&code, nil)
	session.Finish()
	found := false
	for _, r := range records.records {
		if r.Stream == "stdout" {
			found = true
			require.Equal(t, "claude", r.Source)
			require.Equal(t, "claude.stream-json", r.Format)
			require.Equal(t, "2.1.287", r.FormatVersion)
			require.Equal(t, raw, *r.Body.Inline)
			require.NoError(t, r.Validate())
		}
	}
	require.True(t, found)
}
