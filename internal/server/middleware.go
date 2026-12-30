package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/webui"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type browserSessionKey struct{}
type originalRequestKey struct{}

func requestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := logging.NewContext(r.Context(), slog.String(logging.RequestID, uuid.NewString()))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func limitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiPrefix) && r.Header.Get(headerContentType) == "" && r.Body != nil {
			r.Header.Set(headerContentType, jsonContentType)
		}
		r.Body = http.MaxBytesReader(w, r.Body, requestBodyLimit(r))
		if r.Method == http.MethodPost && r.URL.Path == agentPath && !readAgentEnvelope(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requestBodyLimit(r *http.Request) int64 {
	if r.URL.Path == mcpPath {
		return mcpBodyLimit
	}
	if r.Method == http.MethodPost {
		switch r.URL.Path {
		case agentPath:
			return messageBodyLimit
		case workItemsPath:
			return creationBodyLimit
		}
	}
	return bodyLimit
}

func readAgentEnvelope(w http.ResponseWriter, r *http.Request) bool {
	// Consume the complete bounded envelope so trailing whitespace/data cannot
	// evade the budget when the generated decoder stops after its first value.
	body, err := io.ReadAll(r.Body)
	closeErr := r.Body.Close()
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return false
		}
		writeAgentError(w, agentParseErrorCode, "Could not read JSON-RPC request.")
		return false
	}
	if closeErr != nil {
		slog.WarnContext(r.Context(), "close agent request body", logging.Error, closeErr)
	}
	if !json.Valid(body) {
		writeAgentError(w, agentParseErrorCode, "Invalid JSON-RPC request.")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

func publicPage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", noStore)
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (h *handlers) browserSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		document := workspaceDocument(r)
		origins := r.Header.Values("Origin")
		sameOrigin := len(origins) == 1 && origins[0] == h.options.Browser.Origin()
		logout := r.Method == http.MethodPost && r.URL.Path == browserSessionPath
		w.Header().Set("Cache-Control", noStore)
		reject := func(err error) {
			if !errors.Is(err, github.ErrUnauthorized) {
				writeResponseError(w, r, err)
				return
			}
			// Sign-out is idempotent for an already expired or missing session.
			if logout && sameOrigin {
				http.SetCookie(w, github.Clear(github.SessionCookie))
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if document {
				http.Redirect(w, r, signInPath+"?"+url.Values{returnToParam: {r.URL.RequestURI()}}.Encode(), http.StatusSeeOther)
			} else {
				writeError(w, http.StatusUnauthorized, unauthorizedCode, "Sign in to continue.")
			}
		}
		ctx, credential, err := h.options.Browser.ReadCredential(r)
		if err != nil {
			reject(err)
			return
		}
		if !validSessionRequest(w, r, sameOrigin, credential.UserID) {
			return
		}
		// Inspecting or ending the session must not keep it alive. Every other
		// admitted workspace request extends the idle deadline.
		session, err := h.options.Browser.Authorize(ctx, credential, r.URL.Path != browserSessionPath)
		if err != nil {
			reject(err)
			return
		}
		ctx = actors.WithActor(ctx, session.Actor())
		ctx = logging.Enrich(context.WithValue(ctx, browserSessionKey{}, session), slog.Int64("github_user_id", session.UserID))
		if document {
			ctx = webui.WithSession(ctx, session.UserID, session.Login, session.ExpiresAt)
		}
		ctx, cancel := context.WithDeadline(ctx, session.ExpiresAt)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func validSessionRequest(w http.ResponseWriter, r *http.Request, sameOrigin bool, userID int64) bool {
	mutating := r.Method != http.MethodGet && r.Method != http.MethodHead
	if mutating && !sameOrigin {
		writeError(w, http.StatusForbidden, forbiddenCode, "Request origin is not allowed.")
		return false
	}
	if expected := r.Header.Values(userIDHeader); (mutating || len(expected) != 0) &&
		(len(expected) != 1 || expected[0] != strconv.FormatInt(userID, 10)) {
		w.Header().Set(sessionChangedHeader, "true")
		writeError(w, http.StatusConflict, sessionChangedCode, "The signed-in user changed. Reload the workspace.")
		return false
	}
	return true
}

type webhookKey struct{}

// CallbackVerifier authenticates one delivery and returns the signed provider task ID.
type CallbackVerifier interface {
	AuthenticateCallback(context.Context, http.Header, string, string) (string, error)
}

func (h *handlers) authenticateCallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, delegationID := r.PathValue("id"), r.PathValue("delegationId")
		if !workitems.ID(id).Valid() || !delegations.ID(delegationID).Valid() || r.URL.ForceQuery || r.URL.RawQuery != "" {
			writeError(w, http.StatusBadRequest, errorCodeInvalidRequest, invalidRequestMessage)
			return
		}
		signedTask, err := h.options.Callback.AuthenticateCallback(r.Context(), r.Header, id, delegationID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, unauthorizedCode, "Valid kagent callback credentials are required.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), webhookKey{}, signedTask)))
	})
}
