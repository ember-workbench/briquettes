package rest

import (
	"context"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/logging"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func executionLogContext(ctx context.Context, id string) context.Context {
	if stepcontract.ValidID(id) {
		return logging.Enrich(ctx, slog.String(logging.ExecutionID, id))
	}
	return ctx
}
