package server

import (
	"context"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/operatorauth"
	"github.com/ember-workbench/briquettes/internal/webui"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	loginPath             = "/api/auth/github/login"
	signInPath            = "/sign-in"
	responsesPath         = "/api/work-items/{id}/tasks/{taskId}/responses"
	returnToParam         = "return_to"
	signInErrorParam      = "error"
	noStore               = "no-store"
	unauthorizedCode      = "unauthorized"
	forbiddenCode         = "forbidden"
	operatorChangedCode   = "operator_changed"
	operatorHeader        = "X-Briquettes-Operator"
	operatorChangedHeader = "X-Briquettes-Session-Changed"
)

//go:embed sign-in.html
var signInHTML string

var signInPage = template.Must(template.New("sign-in").Parse(signInHTML))

type operatorKey struct{}
type webhookKey struct{}

// BrowserAuthentication establishes and reads GitHub-backed Briquettes sessions.
type BrowserAuthentication interface {
	Begin(string) (string, *http.Cookie, error)
	Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error)
	Read(*http.Request) (operatorauth.Session, error)
	Origin() string
}

// CallbackVerifier authenticates one delivery and returns the signed provider task ID.
type CallbackVerifier interface {
	AuthenticateCallback(context.Context, http.Header, string, string) (string, error)
}

// BeginGitHubLogin sends the browser to GitHub with a short-lived challenge cookie.
func (h *handlers) BeginGitHubLogin(ctx context.Context, r briquettesapi.BeginGitHubLoginRequestObject) (briquettesapi.BeginGitHubLoginResponseObject, error) {
	if h.options.Browser == nil {
		return briquettesapi.BeginGitHubLogin303Response{Headers: briquettesapi.BeginGitHubLogin303ResponseHeaders{Location: signInPath}}, nil
	}
	destination, cookie, err := h.options.Browser.Begin(token(r.Params.ReturnTo))
	if err != nil {
		return nil, err
	}
	return briquettesapi.BeginGitHubLogin303Response{Headers: briquettesapi.BeginGitHubLogin303ResponseHeaders{Location: destination, SetCookie: cookie.String()}}, nil
}

type loginResult struct {
	location string
	session  *http.Cookie
}

func (result loginResult) VisitFinishGitHubLoginResponse(w http.ResponseWriter) error {
	http.SetCookie(w, operatorauth.Clear(operatorauth.ChallengeCookie))
	if result.session != nil {
		http.SetCookie(w, result.session)
	}
	w.Header().Set("Location", result.location)
	w.WriteHeader(http.StatusSeeOther)
	return nil
}

// FinishGitHubLogin establishes a Briquettes session after GitHub confirms team membership.
func (h *handlers) FinishGitHubLogin(ctx context.Context, r briquettesapi.FinishGitHubLoginRequestObject) (briquettesapi.FinishGitHubLoginResponseObject, error) {
	if h.options.Browser == nil {
		return loginResult{location: signInPath}, nil
	}
	request := ctx.Value(agentHTTPRequestKey{}).(*http.Request)
	location, cookie, err := h.options.Browser.Finish(ctx, request, token(r.Params.Code), token(r.Params.State))
	if err != nil {
		outcome := "failed"
		if errors.Is(err, operatorauth.ErrForbidden) {
			outcome = "denied"
		} else if !errors.Is(err, operatorauth.ErrUnauthorized) {
			slog.WarnContext(ctx, "GitHub sign-in failed", logging.Error, err)
		}
		return loginResult{location: signInPath + "?" + url.Values{signInErrorParam: {outcome}}.Encode()}, nil
	}
	return loginResult{location: location, session: cookie}, nil
}

// GetOperatorSession returns the current operator and the expiry enforced by Briquettes.
func (h *handlers) GetOperatorSession(ctx context.Context, _ briquettesapi.GetOperatorSessionRequestObject) (briquettesapi.GetOperatorSessionResponseObject, error) {
	if session, ok := ctx.Value(operatorKey{}).(operatorauth.Session); ok {
		return briquettesapi.GetOperatorSession200JSONResponse{Login: session.Login, ExpiresAt: session.ExpiresAt}, nil
	}
	return briquettesapi.GetOperatorSession401JSONResponse{UnauthorizedJSONResponse: briquettesapi.UnauthorizedJSONResponse{Code: unauthorizedCode, Message: "Sign in to continue."}}, nil
}

// EndOperatorSession clears the signed session from the requesting browser.
func (h *handlers) EndOperatorSession(context.Context, briquettesapi.EndOperatorSessionRequestObject) (briquettesapi.EndOperatorSessionResponseObject, error) {
	return briquettesapi.EndOperatorSession204Response{Headers: briquettesapi.EndOperatorSession204ResponseHeaders{SetCookie: operatorauth.Clear(operatorauth.SessionCookie).String()}}, nil
}

func workspaceDocument(r *http.Request) bool {
	clean := path.Clean(r.URL.Path)
	const conversations = "/conversations"
	const items = "/work-items"
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && (clean == "/" || clean == conversations || clean == items ||
		strings.HasPrefix(clean, conversations+"/") || strings.HasPrefix(clean, items+"/"))
}

func serveSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var message string
	switch r.URL.Query().Get(signInErrorParam) {
	case "denied":
		message = "Ask a Briquettes operator administrator to add you to the access team."
	case "failed":
		message = "GitHub sign-in could not be completed. Try again."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		_ = signInPage.Execute(w, struct{ URL, Message string }{
			loginPath + "?" + url.Values{returnToParam: {operatorauth.ReturnTo(r.URL.Query().Get(returnToParam))}}.Encode(), message,
		})
	}
}

func (h *handlers) authorizeOperator(w http.ResponseWriter, r *http.Request) (*http.Request, context.CancelFunc, bool) {
	ctx := r.Context()
	if h.options.Browser == nil {
		return r, func() {}, true
	}
	clean := path.Clean(r.URL.Path)
	if clean == signInPath || clean == loginPath || clean == operatorauth.CallbackPath || clean == agentCardPath {
		w.Header().Set("Cache-Control", noStore)
		w.Header().Set("Referrer-Policy", "no-referrer")
		return r, func() {}, true
	}
	document := workspaceDocument(r)
	if !document && !strings.HasPrefix(clean, apiPrefix) {
		return r, func() {}, true
	}
	w.Header().Set("Cache-Control", noStore)
	session, err := h.options.Browser.Read(r)
	if err != nil {
		if document {
			http.Redirect(w, r, signInPath+"?"+url.Values{returnToParam: {r.URL.RequestURI()}}.Encode(), http.StatusSeeOther)
		} else {
			writeError(w, http.StatusUnauthorized, unauthorizedCode, "Sign in to continue.")
		}
		return r, nil, false
	}
	mutating := r.Method != http.MethodGet && r.Method != http.MethodHead
	if mutating {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != h.options.Browser.Origin() {
			writeError(w, http.StatusForbidden, forbiddenCode, "Request origin is not allowed.")
			return r, nil, false
		}
	}
	if expected := r.Header.Values(operatorHeader); (mutating || len(expected) != 0) &&
		(len(expected) != 1 || expected[0] != strconv.FormatInt(session.UserID, 10)) {
		w.Header().Set(operatorChangedHeader, "true")
		writeError(w, http.StatusConflict, operatorChangedCode, "The active operator changed. Reload the workspace.")
		return r, nil, false
	}
	ctx = logging.Enrich(context.WithValue(ctx, operatorKey{}, session), slog.Int64("github_user_id", session.UserID))
	if document {
		ctx = webui.WithOperator(ctx, session.UserID, session.Login, session.ExpiresAt)
	}
	ctx, cancel := context.WithDeadline(ctx, session.ExpiresAt)
	return r.WithContext(ctx), cancel, true
}

func auditOperator(ctx context.Context, action, target string, err error) {
	if _, ok := ctx.Value(operatorKey{}).(operatorauth.Session); !ok {
		return
	}
	outcome := "accepted"
	if err != nil {
		outcome = "failed"
	}
	if !workitems.ValidID(target) {
		target = ""
	}
	slog.InfoContext(ctx, "operator action", "action", action, "target", target, "outcome", outcome)
}
