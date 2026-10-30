package logging

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"sync"
)

// StreamChunkSize bounds input bytes in each structured process-output log entry.
const StreamChunkSize = 16 << 10

// Stream bytes are base64 encoded so binary data and split UTF-8 are lossless.
// Logger failures never stop the process pipe drain.
type streamWriter struct {
	mu     sync.Mutex
	ctx    context.Context
	logger *slog.Logger
	stream string
	offset int64
}

// NewStreamWriter creates a bounded structured logger for one process output stream.
func NewStreamWriter(ctx context.Context, logger *slog.Logger, stream string) io.Writer {
	if logger == nil {
		logger = slog.Default()
	}
	return &streamWriter{ctx: ctx, logger: logger, stream: stream}
}

// Write emits base64 output chunks with stream offsets and available correlation identity.
func (w *streamWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	size := len(data)
	for len(data) > 0 {
		n := min(len(data), StreamChunkSize)
		w.logger.InfoContext(w.ctx, "process output", "stream", w.stream, "offset", w.offset, "data", base64.StdEncoding.EncodeToString(data[:n]))
		w.offset += int64(n)
		data = data[n:]
	}
	return size, nil
}
