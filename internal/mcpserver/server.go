// Package mcpserver translates Briquettes's native tools to application operations.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/auth"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/mcpserver/toolnames"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	implementationName    = "briquettes"
	implementationVersion = "1"
)

// Catalog reads all retained repository observations.
type Catalog interface {
	List(context.Context) ([]repositories.Repository, error)
}

// Queries resolves the calling session and reads work item projections.
type Queries interface {
	ListExperts(context.Context, workitems.ID) ([]workitems.Expert, error)
	ConversationWorkItemID(context.Context, string) (workitems.ID, error)
	FindWorkItems(context.Context) ([]workitems.Detail, error)
	GetWorkItem(context.Context, workitems.ID) (workitems.Detail, error)
}

// Commands closes the current item on behalf of its foreman.
type Commands interface {
	CompleteWorkItem(context.Context, workitems.ID, workitems.CompleteRequest) error
}

// Experts handles delegated messages and responses.
type Experts interface {
	SendExpertMessage(context.Context, workitems.ID, delegations.MessageRequest) (delegations.ID, error)
	GetExpertResponse(context.Context, workitems.ID, delegations.ResponseRequest) (delegations.Response, error)
}

// Sandboxes admits preparation and executes tools for the assigned session.
type Sandboxes interface {
	RequestSandbox(context.Context, workitems.ID) (sandboxes.RequestResponse, error)
	GetSandbox(context.Context, string) (sandboxes.Snapshot, error)
	Execute(context.Context, string, json.RawMessage, string) (string, error)
}

// Services binds each tool group to its owner.
type Services struct {
	Catalog   Catalog
	Queries   Queries
	Commands  Commands
	Experts   Experts
	Sandboxes Sandboxes
}

// New returns a stateless Streamable HTTP handler. The supplied authenticator
// establishes the agent identity for discovery and tool calls.
func New(services Services, authenticate auth.AuthenticateAgent) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: implementationName, Version: implementationVersion}, nil)
	registerCatalog(server, services.Catalog)
	registerTools(server, services.Queries, services.Commands)
	registerExpertTools(server, services.Queries, services.Experts)
	registerSandboxTools(server, services.Queries, services.Sandboxes)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	return auth.ProtectAgent(handler, authenticate)
}

// addWorkItemTool resolves the authenticated conversation before calling an item operation.
func addWorkItemTool[In, Out any](server *mcp.Server, service Queries, tool *mcp.Tool, handler func(context.Context, In, workitems.ID) (Out, error)) {
	addTool(server, tool, func(ctx context.Context, in In, sessionID string) (Out, error) {
		workItemID, err := service.ConversationWorkItemID(ctx, sessionID)
		if err != nil {
			var zero Out
			return zero, err
		}
		return handler(ctx, in, workItemID)
	})
}

func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler func(context.Context, In, string) (Out, error)) {
	mcp.AddTool(server, tool, func(ctx context.Context, r *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		var output Out
		// The SDK treats explicit null like omitted arguments during schema validation.
		// Discovery permits omission but requires any supplied value to be an object.
		if (tool.Name == toolListRepositories || tool.Name == toolnames.ListExperts) && bytes.Equal(bytes.TrimSpace(r.Params.Arguments), []byte("null")) {
			return nil, output, apperr.ErrInvalid
		}
		ctx, sessionID, err := attributedContext(ctx, tool.Name)
		if err != nil {
			return nil, output, err
		}
		output, err = handler(ctx, input, sessionID)
		return nil, output, toolError(ctx, err)
	})
}

// toolError owns diagnostics before the SDK translates the error into tool content.
func toolError(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, apperr.ErrInvalid) || errors.Is(err, apperr.ErrNotFound) {
		return err
	}
	slog.ErrorContext(ctx, "MCP tool operation failed", logging.Error, err)
	if errors.Is(err, apperr.ErrUnavailable) {
		return apperr.ErrUnavailable
	}
	return err
}

func attributedContext(ctx context.Context, name string) (context.Context, string, error) {
	ctx = logging.NewContext(ctx, slog.String("tool", name))
	if actor, ok := actors.FromContext(ctx); ok && actor.Agent != nil {
		return logging.Enrich(ctx, slog.String("actor_id", actor.ID), slog.String("session_id", actor.Agent.SessionID)), actor.Agent.SessionID, nil
	}
	return ctx, "", apperr.ErrInvalid
}
