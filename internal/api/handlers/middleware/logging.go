package middleware

import (
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	"github.com/ember-workbench/briquettes/internal/logging"
)

// LogRequests records request identity, status and completion at the HTTP boundary.
func LogRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		ctx := logging.NewContext(r.Context(), slog.String(logging.RequestID, rand.Text()))
		r = r.WithContext(ctx)
		response := respond.Track(w)
		completed := false
		defer func() {
			slog.InfoContext(ctx, "http request", "method", r.Method, "route", r.Pattern,
				"status", response.Status(), "response_complete", completed, logging.DurationMS, time.Since(started).Milliseconds())
		}()
		next.ServeHTTP(response, r)
		completed = true
	})
}
