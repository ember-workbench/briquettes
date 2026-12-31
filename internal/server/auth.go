package server

import (
	"context"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	loginPath            = "/api/auth/github/login"
	browserSessionPath   = "/api/auth/session"
	signInPath           = "/sign-in"
	returnToParam        = "returnTo"
	signInErrorParam     = "error"
	noStore              = "no-store"
	unauthorizedCode     = "unauthorized"
	forbiddenCode        = "forbidden"
	sessionChangedCode   = "session_changed"
	userIDHeader         = "X-Briquettes-User-ID"
	sessionChangedHeader = "X-Briquettes-Session-Changed"
)

//go:embed sign-in.html
var signInHTML string

var signInPage = template.Must(template.New("sign-in").Parse(signInHTML))

// BrowserAuthentication establishes, admits, renews and revokes GitHub-backed Briquettes sessions.
type BrowserAuthentication interface {
	Begin(context.Context, string) (string, *http.Cookie, error)
	Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error)
	ReadCredential(*http.Request) (context.Context, github.Credential, error)
	Authorize(context.Context, github.Credential, bool) (github.Session, error)
	End(context.Context) error
	Origin() string
}

// BeginGitHubLogin sends the browser to GitHub with a short-lived challenge cookie.
func (h *handlers) BeginGitHubLogin(ctx context.Context, r briquettesapi.BeginGitHubLoginRequestObject) (briquettesapi.BeginGitHubLoginResponseObject, error) {
	if h.options.Browser == nil {
		return briquettesapi.BeginGitHubLogin303Response{Headers: briquettesapi.BeginGitHubLogin303ResponseHeaders{Location: signInPath}}, nil
	}
	destination, cookie, err := h.options.Browser.Begin(ctx, token(r.Params.ReturnTo))
	if err != nil {
		return nil, err
	}
	return briquettesapi.BeginGitHubLogin303Response{Headers: briquettesapi.BeginGitHubLogin303ResponseHeaders{Location: destination, SetCookie: cookie.String()}}, nil
}

// FinishGitHubLogin establishes a Briquettes session after GitHub confirms team membership.
func (h *handlers) FinishGitHubLogin(ctx context.Context, r briquettesapi.FinishGitHubLoginRequestObject) (briquettesapi.FinishGitHubLoginResponseObject, error) {
	if h.options.Browser == nil {
		return loginResult{location: signInPath}, nil
	}
	request := ctx.Value(originalRequestKey{}).(*http.Request)
	location, cookie, err := h.options.Browser.Finish(ctx, request, token(r.Params.Code), token(r.Params.State))
	if err != nil {
		outcome := "failed"
		if errors.Is(err, github.ErrForbidden) {
			outcome = "denied"
		} else if !errors.Is(err, github.ErrUnauthorized) {
			slog.WarnContext(ctx, "GitHub sign-in failed", logging.Error, err)
		}
		return loginResult{location: signInPath + "?" + url.Values{signInErrorParam: {outcome}}.Encode()}, nil
	}
	_, _ = location, cookie
	return loginResult{location: signInPath + "?error=failed"}, nil
}

// GetBrowserSession returns the current user and the expiry enforced by Briquettes.
func (h *handlers) GetBrowserSession(ctx context.Context, _ briquettesapi.GetBrowserSessionRequestObject) (briquettesapi.GetBrowserSessionResponseObject, error) {
	if session, ok := ctx.Value(browserSessionKey{}).(github.Session); ok {
		return briquettesapi.GetBrowserSession200JSONResponse{ID: strconv.FormatInt(session.UserID, 10), Name: session.Login, ExpiresAt: session.ExpiresAt}, nil
	}
	return briquettesapi.GetBrowserSession401JSONResponse{Code: unauthorizedCode, Message: "Sign in to continue."}, nil
}

// EndBrowserSession revokes the session and clears the browser's credential.
func (h *handlers) EndBrowserSession(ctx context.Context, _ briquettesapi.EndBrowserSessionRequestObject) (briquettesapi.EndBrowserSessionResponseObject, error) {
	_, ok := ctx.Value(browserSessionKey{}).(github.Session)
	if !ok {
		return briquettesapi.EndBrowserSession401JSONResponse{Code: unauthorizedCode, Message: "Sign in to continue."}, nil
	}
	if err := h.options.Browser.End(ctx); err != nil {
		return nil, err
	}
	return briquettesapi.EndBrowserSession204Response{Headers: briquettesapi.EndBrowserSession204ResponseHeaders{SetCookie: github.Clear(github.SessionCookie).String()}}, nil
}

type loginResult struct {
	location string
	session  *http.Cookie
}

func (result loginResult) VisitFinishGitHubLoginResponse(w http.ResponseWriter) error {
	http.SetCookie(w, github.Clear(github.ChallengeCookie))
	if result.session != nil {
		http.SetCookie(w, result.session)
	}
	w.Header().Set("Location", result.location)
	w.WriteHeader(http.StatusSeeOther)
	return nil
}

func serveSignIn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var message string
	switch r.URL.Query().Get(signInErrorParam) {
	case "denied":
		message = "Ask a Briquettes administrator to add you to the access team."
	case "failed":
		message = "GitHub sign-in could not be completed. Try again."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		_ = signInPage.Execute(w, struct{ URL, Message string }{
			loginPath + "?" + url.Values{returnToParam: {github.ReturnTo(r.URL.Query().Get(returnToParam))}}.Encode(), message,
		})
	}
}
