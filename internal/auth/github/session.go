// Package github authenticates browser users with the organization GitHub App.
package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"

	"github.com/ember-workbench/briquettes/internal/actors"
)

const (
	// SessionCookie is the name of the host-only session credential.
	SessionCookie = "__Host-briquettes-session"
	// ChallengeCookie binds a GitHub authorization response to the browser that started it.
	ChallengeCookie = "__Host-briquettes-login"
	// DefaultLifetime caps the time between GitHub logins.
	DefaultLifetime = 8 * time.Hour
	// DefaultIdleTimeout is the duration of a browser session without authenticated requests.
	DefaultIdleTimeout     = 30 * time.Minute
	minimumSessionDuration = time.Second
	challengeLifetime      = 10 * time.Minute
	maxCookieLength        = 4096
	maxReturnLength        = 2048
	userIDKey              = "user_id"
	loginKey               = "login"
	idleExpiryKey          = "idle_expiry"
	stateKey               = "state"
	verifierKey            = "verifier"
	returnToKey            = "return_to"
	githubIssuer           = "https://github.com"
)

// ErrUnauthorized indicates a missing, expired, or invalid browser credential.
var ErrUnauthorized = errors.New("browser authentication required")

// ErrForbidden indicates that GitHub did not confirm direct team membership.
var ErrForbidden = errors.New("GitHub team membership required")

// Session identifies the user and the current deadline for access.
type Session struct {
	UserID    int64     `json:"id"`
	Login     string    `json:"login"`
	ExpiresAt time.Time `json:"exp"`
}

// Actor identifies the authenticated GitHub account independently of its login.
func (s Session) Actor() actors.Actor {
	return actors.Actor{Issuer: githubIssuer, ID: strconv.FormatInt(s.UserID, 10), Name: s.Login}
}

// Credential identifies an authenticated user whose session has been loaded into
// the request context. Authorize extends the idle timeout after origin and user
// identity checks have passed.
type Credential struct {
	UserID int64
	Login  string
}

func newSessionManager(store scs.Store, lifetime, idleTimeout time.Duration) *scs.SessionManager {
	manager := scs.New()
	manager.Store = store
	manager.Lifetime = lifetime
	manager.IdleTimeout = idleTimeout
	manager.HashTokenInStore = true
	return manager
}

func readToken(r *http.Request, name string) (string, error) {
	cookies := r.CookiesNamed(name)
	if len(cookies) != 1 || cookies[0].Value == "" || len(cookies[0].Value) > maxCookieLength {
		return "", ErrUnauthorized
	}
	return cookies[0].Value, nil
}

// ReadCredential loads a live browser session without renewing it. The returned
// context carries SCS's request-local session data for Authorize and End.
func (s *Service) ReadCredential(r *http.Request) (context.Context, Credential, error) {
	token, err := readToken(r, SessionCookie)
	if err != nil {
		return r.Context(), Credential{}, err
	}
	ctx, err := s.sessions.Load(r.Context(), token)
	if err != nil {
		return r.Context(), Credential{}, err
	}
	userID := s.sessions.GetInt64(ctx, userIDKey)
	login := s.sessions.GetString(ctx, loginKey)
	if userID <= 0 || login == "" || !s.sessions.Deadline(ctx).After(time.Now()) {
		return ctx, Credential{}, ErrUnauthorized
	}
	return ctx, Credential{UserID: userID, Login: login}, nil
}

// Authorize optionally renews the loaded session after request identity checks.
// SCS caps the sliding deadline at the original absolute lifetime.
func (s *Service) Authorize(ctx context.Context, credential Credential, renew bool) (Session, error) {
	expiresAt := time.UnixMilli(s.sessions.GetInt64(ctx, idleExpiryKey)).UTC()
	if renew {
		rememberIdleDeadline(s.sessions, ctx)
		var err error
		_, expiresAt, err = s.sessions.Commit(ctx)
		if err != nil {
			return Session{}, err
		}
	}
	return Session{UserID: credential.UserID, Login: credential.Login, ExpiresAt: expiresAt}, nil
}

// End revokes the loaded session in the shared store.
func (s *Service) End(ctx context.Context) error {
	return s.sessions.Destroy(ctx)
}

// SCS exposes the absolute deadline and the expiry returned by Commit. Retain
// the anticipated idle deadline in session data for read-only status checks.
// Commit uses a slightly later clock reading, so this deadline is conservative.
func rememberIdleDeadline(manager *scs.SessionManager, ctx context.Context) {
	deadline := manager.Deadline(ctx)
	idle := time.Now().Add(manager.IdleTimeout).UTC()
	if idle.Before(deadline) {
		deadline = idle
	}
	manager.Put(ctx, idleExpiryKey, deadline.UnixMilli())
}

// Origin is the canonical HTTPS origin for browser requests and OAuth redirects.
func (s *Service) Origin() string { return s.origin }

// Clear expires a browser cookie using the same host and path attributes as issuance.
func Clear(name string) *http.Cookie {
	return cookie(name, "", time.Unix(1, 0).UTC(), -1)
}

func cookie(name, value string, expiry time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", Expires: expiry,
		MaxAge: maxAge, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// ReturnTo accepts a workspace-relative destination and falls back to the root.
func ReturnTo(raw string) string {
	if len(raw) > maxReturnLength || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host != "" || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\t") {
		return "/"
	}
	if u.Path != "/" && u.Path != "/work-items" && !strings.HasPrefix(u.Path, "/work-items/") {
		return "/"
	}
	return u.RequestURI()
}
