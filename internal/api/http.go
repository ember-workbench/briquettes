// Package api exposes the same job service over HTTP and A2A.
// It owns request/response translation, not workflow execution or persistence.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/a2aproject/a2a-go/a2asrv"
	"github.com/ember-workbench/briquettes/internal/artifact"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Jobs is the application boundary used by both transports. The implementation
// is backed by Temporal; the handlers don't need a Temporal client or SDK types.
type Jobs interface {
	Submit(context.Context, Request) (Submission, error)
	Status(context.Context, string) (Status, error)
	Cancel(context.Context, string) error
	Health(context.Context) error
}

type Config struct {
	PublicURL string
	Artifacts *artifact.Store
	History   *HistoryConfig
}

// NewHandler composes generated REST routing and the SDK-owned A2A protocol.
func NewHandler(jobs Jobs, config Config) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(agentCard(config.PublicURL)))
	mux.Handle("POST /a2a", a2asrv.NewJSONRPCHandler(&a2aHandler{jobs: jobs}))
	mux.Handle("/", newRESTHandler(jobs, config))
	return requestLogging(mux)
}

func writeJSON(ctx context.Context, w http.ResponseWriter, status int, value any) {
	w.Header().Set(contentTypeHeader, jsonMediaType)
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.ErrorContext(ctx, "write HTTP response", "error", err)
	}
}

func writeError(ctx context.Context, w http.ResponseWriter, status int, err error) {
	writeJSON(ctx, w, status, wire.Error{Error: err.Error()})
}
