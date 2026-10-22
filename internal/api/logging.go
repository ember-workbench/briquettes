package api

import (
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/logging"
)

func requestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		ctx := logging.NewContext(r.Context(), slog.String(logging.RequestID, rand.Text()))
		r = r.WithContext(ctx)
		response := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		completed := false
		defer func() {
			slog.InfoContext(ctx, "http request", "method", r.Method, "route", r.Pattern,
				"status", response.status, "response_complete", completed, logging.DurationMS, time.Since(started).Milliseconds())
		}()
		next.ServeHTTP(response, r)
		completed = true
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(status int) {
	if !w.wrote && (status >= http.StatusOK || status == http.StatusSwitchingProtocols) {
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

// Unwrap keeps net/http response-controller operations available to handlers.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) FlushError() error {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusWriter) Flush() { _ = w.FlushError() }
