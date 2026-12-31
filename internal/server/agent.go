package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/http"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	ka "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/delegations"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	agentPath                  = "/api/a2a"
	agentCardPath              = "/.well-known/agent-card.json"
	agentBinding               = "JSONRPC"
	agentImplementationVersion = "1"
	agentJSONRPCVersion        = "2.0"
	agentInternalErrorCode     = -32603
	agentParseErrorCode        = -32700
	agentKeepAliveInterval     = 15 * time.Second
	agentWriteTimeout          = 10 * time.Second
)

// CallAgent hands the validated generated route to the pinned A2A protocol binding.
// The SDK owns protocol dispatch, error envelopes and SSE encoding. Caller context
// cancellation releases the request/observation, not the accepted execution.
func (h *handlers) CallAgent(ctx context.Context, r briquettesapi.CallAgentRequestObject) (briquettesapi.CallAgentResponseObject, error) {
	body, err := json.Marshal(r.Body)
	if err != nil {
		return nil, err
	}
	return agentResponse{ctx: ctx, handler: h.options.Agent, body: body}, nil
}

// GetAgentCard advertises only the standard binding and capabilities Briquettes exposes.
func (h *handlers) GetAgentCard(_ context.Context, _ briquettesapi.GetAgentCardRequestObject) (briquettesapi.GetAgentCardResponseObject, error) {
	origin := h.options.Browser.Origin()
	return briquettesapi.GetAgentCard200JSONResponse{
		"name": "Briquettes", "description": "Coordinates specialist work through a foreman and shared work items.",
		"version":             agentImplementationVersion,
		"supportedInterfaces": []any{map[string]any{"url": origin + agentPath, "protocolBinding": agentBinding, "protocolVersion": string(a2a.Version)}},
		"defaultInputModes":   []string{"text/plain", "application/json"}, "defaultOutputModes": []string{"text/plain", "application/json"},
		"capabilities": map[string]any{"streaming": true, "pushNotifications": false, "extensions": []any{map[string]any{"uri": ka.HITLExtensionURI, "description": "Structured user questions", "required": false}}},
		"skills":       []any{},
	}, nil
}

// ReceiveResponse acknowledges response availability after recording the event.
// The response text is retrieved independently through the expert's read tool.
func (h *handlers) ReceiveResponse(ctx context.Context, r briquettesapi.ReceiveResponseRequestObject) (briquettesapi.ReceiveResponseResponseObject, error) {
	body, err := json.Marshal(r.Body)
	if err != nil {
		return nil, apperr.ErrInvalid
	}
	ref, ready, err := delegateadapter.DecodeResponseWebhook(body)
	if err != nil {
		return nil, apperr.ErrInvalid
	}
	if expected, ok := ctx.Value(webhookKey{}).(string); ok && expected != ref.TaskID {
		return briquettesapi.ReceiveResponse403JSONResponse{Code: forbiddenCode, Message: "Callback task does not match its credential."}, nil
	}
	if !ready {
		return briquettesapi.ReceiveResponse204Response{}, nil
	}
	itemID, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	delegationID, err := delegations.ParseID(r.DelegationID)
	if err != nil {
		return nil, err
	}
	err = h.options.Responses.HandleExpertResponseEvent(ctx, itemID, delegations.ExpertResponseEvent{
		DelegationID: delegationID, Payload: body,
	})
	if errors.Is(err, apperr.ErrNotFound) {
		return briquettesapi.ReceiveResponse404JSONResponse{Code: errorCodeNotFound, Message: workItemNotFoundMessage}, nil
	}
	if err != nil {
		return nil, err
	}
	return briquettesapi.ReceiveResponse204Response{}, nil
}

type agentResponse struct {
	ctx     context.Context
	handler http.Handler
	body    []byte
}

func (a agentResponse) VisitCallAgentResponse(w http.ResponseWriter) error {
	original, ok := a.ctx.Value(originalRequestKey{}).(*http.Request)
	if !ok || a.handler == nil {
		w.Header().Set(headerContentType, jsonContentType)
		// Unavailable transport is a protocol error, not a task acceptance.
		var request struct {
			ID any `json:"id"`
		}
		_ = json.Unmarshal(a.body, &request)
		return json.NewEncoder(w).Encode(struct {
			JSONRPC string         `json:"jsonrpc"`
			ID      any            `json:"id"`
			Error   map[string]any `json:"error"`
		}{agentJSONRPCVersion, request.ID, map[string]any{"code": agentInternalErrorCode, "message": unavailableMessage}})
	}
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	request := original.Clone(ctx)
	request.Body = io.NopCloser(bytes.NewReader(a.body))
	request.ContentLength = int64(len(a.body))
	a.handler.ServeHTTP(&agentWriter{ResponseWriter: w, controller: http.NewResponseController(w), cancel: cancel}, request)
	return nil
}

func writeAgentError(w http.ResponseWriter, code int, message string) {
	w.Header().Set(headerContentType, jsonContentType)
	_ = json.NewEncoder(w).Encode(struct {
		JSONRPC string         `json:"jsonrpc"`
		ID      any            `json:"id"`
		Error   map[string]any `json:"error"`
	}{agentJSONRPCVersion, nil, map[string]any{"code": code, "message": message}})
}

// NewAgentHandler binds native A2A operations to JSON-RPC with idle SSE heartbeats.
// Closing an HTTP observation releases its subscription, not the accepted task.
func NewAgentHandler(gateway a2asrv.RequestHandler) http.Handler {
	return a2asrv.NewJSONRPCHandler(auditedAgent{gateway}, a2asrv.WithTransportKeepAlive(agentKeepAliveInterval))
}

type auditedAgent struct{ a2asrv.RequestHandler }

func (a auditedAgent) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	result, err := a.RequestHandler.SendMessage(ctx, r)
	target := messageTarget(r)
	if task, ok := result.(*a2a.Task); ok && task != nil {
		target = string(task.ID)
	}
	auditAction(ctx, "send_message", target, err)
	return result, err
}

func (a auditedAgent) SendStreamingMessage(ctx context.Context, r *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		audited := false
		for event, err := range a.RequestHandler.SendStreamingMessage(ctx, r) {
			if !audited {
				target := messageTarget(r)
				if task, ok := event.(*a2a.Task); ok && task != nil {
					target = string(task.ID)
				}
				auditAction(ctx, "send_message", target, err)
				audited = true
			}
			if !yield(event, err) {
				return
			}
		}
	}
}

func (a auditedAgent) SubscribeToTask(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		for event, err := range a.RequestHandler.SubscribeToTask(ctx, r) {
			if err != nil || !yield(event, nil) {
				return
			}
		}
	}
}

func (a auditedAgent) CancelTask(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
	result, err := a.RequestHandler.CancelTask(ctx, r)
	auditAction(ctx, "cancel_task", string(r.ID), err)
	return result, err
}

func messageTarget(r *a2a.SendMessageRequest) string {
	if r == nil || r.Message == nil {
		return ""
	}
	if r.Message.TaskID != "" {
		return string(r.Message.TaskID)
	}
	return r.Message.ContextID
}

// agentWriter bounds each write and flush while leaving idle subscriptions open.
type agentWriter struct {
	http.ResponseWriter
	controller *http.ResponseController
	cancel     context.CancelFunc
	err        error
}

func (w *agentWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *agentWriter) deadline(value time.Time) error {
	err := w.controller.SetWriteDeadline(value)
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

func (w *agentWriter) Write(body []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if err := w.deadline(time.Now().Add(agentWriteTimeout)); err != nil {
		return 0, err
	}
	n, err := w.ResponseWriter.Write(body)
	clearErr := w.deadline(time.Time{})
	if err == nil {
		err = clearErr
	}
	w.err = err
	return n, err
}

func (w *agentWriter) Flush() { _ = w.FlushError() }

func (w *agentWriter) FlushError() error {
	if w.err != nil {
		return w.err
	}
	if err := w.deadline(time.Now().Add(agentWriteTimeout)); err != nil {
		w.err = err
		if w.cancel != nil {
			w.cancel()
		}
		return err
	}
	w.err = w.controller.Flush()
	clearErr := w.deadline(time.Time{})
	if w.err == nil {
		w.err = clearErr
	}
	if w.err != nil && w.cancel != nil {
		w.cancel()
	}
	return w.err
}
