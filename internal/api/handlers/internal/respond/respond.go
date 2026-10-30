// Package respond owns HTTP response serialization and committed-response tracking.
package respond

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// ContentTypeHeader names the HTTP content type header.
const ContentTypeHeader = "Content-Type"

// JSONMediaType is the REST response encoding.
const JSONMediaType = "application/json"

// JSON writes a status and JSON response, logging any write failure.
func JSON(ctx context.Context, w http.ResponseWriter, status int, value any) {
	w.Header().Set(ContentTypeHeader, JSONMediaType)
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.ErrorContext(ctx, "write HTTP response", "error", err)
	}
}

// Error writes the public REST error envelope.
func Error(ctx context.Context, w http.ResponseWriter, status int, err error) {
	JSON(ctx, w, status, wire.Error{Error: err.Error()})
}

// Writer tracks committed responses while preserving response-controller operations.
type Writer struct {
	http.ResponseWriter
	status int
	wrote  bool
}

// WriteHeader records the first response status before forwarding it.
func (w *Writer) WriteHeader(status int) {
	if !w.wrote && (status >= http.StatusOK || status == http.StatusSwitchingProtocols) {
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write records an implicit success status before forwarding the body.
func (w *Writer) Write(body []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

// Unwrap keeps net/http response-controller operations available to handlers.
func (w *Writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// FlushError flushes the underlying response through net/http's controller.
func (w *Writer) FlushError() error {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Flush implements http.Flusher for streaming handlers.
func (w *Writer) Flush() { _ = w.FlushError() }

// Track reuses an existing tracked writer or wraps the supplied response.
func Track(w http.ResponseWriter) *Writer {
	if tracked, ok := w.(*Writer); ok {
		return tracked
	}
	return &Writer{ResponseWriter: w, status: http.StatusOK}
}

// Committed reports whether final response headers have been sent.
func (w *Writer) Committed() bool { return w.wrote }

// Status returns the observed response status.
func (w *Writer) Status() int { return w.status }
