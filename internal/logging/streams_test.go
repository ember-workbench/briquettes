package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamWriterReconstructsBytes(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil)))
	ctx := NewContext(context.Background(), slog.String(ExecutionID, "job"), slog.String(SessionID, "session"))
	writer := NewStreamWriter(ctx, logger, "stdout")
	original := bytes.Repeat([]byte{0xff, 0, 0xf0, 0x9f, 0xa6, 0x8a}, 10000)
	for i := 0; i < len(original); {
		end := min(i+17777, len(original))
		n, err := writer.Write(original[i:end])
		require.NoError(t, err)
		require.Equal(t, end-i, n)
		i = end
	}
	decoder := json.NewDecoder(&output)
	var restored []byte
	for decoder.More() {
		var entry struct {
			Data    []byte `json:"data"`
			Stream  string `json:"stream"`
			Offset  int    `json:"offset"`
			Run     string `json:"execution_id"`
			Session string `json:"session_id"`
		}
		require.NoError(t, decoder.Decode(&entry))
		require.LessOrEqual(t, len(entry.Data), 16384)
		require.Equal(t, len(restored), entry.Offset)
		require.Equal(t, "stdout", entry.Stream)
		require.Equal(t, "job", entry.Run)
		require.Equal(t, "session", entry.Session)
		restored = append(restored, entry.Data...)
	}
	require.Equal(t, original, restored)
}
