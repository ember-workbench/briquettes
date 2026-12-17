// Package mcpserver translates Briquettes's native tools to application operations.
package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/signedtoken"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	implementationName    = "briquettes"
	implementationVersion = "1"
)

// Service is the application boundary consumed by the MCP transport.
type Service interface {
	ListRepositories(context.Context) ([]repositories.Repository, error)
	ListExperts(context.Context) ([]experts.Expert, error)
	RequestSandbox(context.Context, workitems.Attribution) (sandboxes.RequestResponse, error)
	SendExpertMessage(context.Context, experts.MessageRequest, workitems.Attribution) (experts.MessageResponse, error)
	GetExpertResponse(context.Context, experts.ResponseRequest, workitems.Attribution) (experts.Response, error)
	FindWorkItems(context.Context) ([]workitems.WorkItem, error)
	GetConversationWorkItem(context.Context, workitems.Attribution) (workitems.WorkItem, error)
	CreateWorkItem(context.Context, workitems.CreateRequest, workitems.Attribution) (string, error)
	CompleteWorkItem(context.Context, workitems.CompleteRequest, workitems.Attribution) (workitems.WorkItem, error)
}

// New returns a stateless Streamable HTTP handler. The supplied authenticator
// establishes the agent identity for discovery and tool calls.
func New(service Service, boxes *sandboxes.Service, authenticate Authenticate) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: implementationName, Version: implementationVersion}, nil)
	registerTools(server, service)
	registerSandboxTools(server, service, boxes)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	return protect(handler, authenticate)
}

func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handler func(context.Context, In, workitems.Attribution) (Out, error)) {
	mcp.AddTool(server, tool, func(ctx context.Context, r *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		var output Out
		// The SDK treats explicit null like omitted arguments during schema validation.
		// Discovery permits omission but requires any supplied value to be an object.
		if (tool.Name == toolListRepositories || tool.Name == toolListExperts) && bytes.Equal(bytes.TrimSpace(r.Params.Arguments), []byte("null")) {
			return nil, output, workitems.ErrInvalid
		}
		ctx, caller, err := attributedContext(ctx, tool.Name)
		if err != nil {
			return nil, output, err
		}
		output, err = handler(ctx, input, caller)
		return nil, output, toolError(ctx, err)
	})
}

// toolError owns diagnostics before the SDK translates the error into tool content.
func toolError(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, workitems.ErrInvalid) || errors.Is(err, workitems.ErrNotFound) {
		return err
	}
	slog.ErrorContext(ctx, "MCP tool operation failed", logging.Error, err)
	if errors.Is(err, workitems.ErrUnavailable) {
		return workitems.ErrUnavailable
	}
	return err
}

func attributedContext(ctx context.Context, name string) (context.Context, workitems.Attribution, error) {
	ctx = logging.NewContext(ctx, slog.String("tool", name))
	if verified, ok := ctx.Value(callerKey{}).(Caller); ok {
		if err := verified.authorize(name); err != nil {
			return ctx, workitems.Attribution{}, err
		}
		caller := verified.Attribution
		return logging.Enrich(ctx, slog.String("actor_id", caller.ActorID), slog.String("session_id", caller.SessionID)), caller, nil
	}
	return ctx, workitems.Attribution{}, signedtoken.ErrInvalid
}
