// Package github authenticates browser users with the organization GitHub App.
package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwt"

	"github.com/ember-workbench/briquettes/internal/actors"
)

const (
	// SessionCookie is the name of the host-only session credential.
	SessionCookie = "__Host-briquettes-session"
	// ChallengeCookie binds a GitHub authorization response to the browser that started it.
	ChallengeCookie = "__Host-briquettes-login"
	// DefaultLifetime is the absolute lifetime of a signed browser session.
	DefaultLifetime     = time.Hour
	challengeLifetime   = 10 * time.Minute
	maxCookieLength     = 4096
	maxReturnLength     = 2048
	minSigningKeyLength = 32
	loginClaim          = "login"
	stateClaim          = "state"
	verifierClaim       = "verifier"
	returnToClaim       = "return_to"
)

// ErrUnauthorized indicates a missing, expired, or invalid browser credential.
var ErrUnauthorized = errors.New("browser authentication required")

// ErrForbidden indicates that GitHub did not confirm direct team membership.
var ErrForbidden = errors.New("GitHub team membership required")

const githubIssuer = "https://github.com"

// Session identifies the user and the instant at which access ends.
type Session struct {
	UserID    int64     `json:"id"`
	Login     string    `json:"login"`
	ExpiresAt time.Time `json:"exp"`
}

// Actor identifies the authenticated GitHub account independently of its login.
func (s Session) Actor() actors.Actor {
	return actors.Actor{Issuer: githubIssuer, ID: strconv.FormatInt(s.UserID, 10), Name: s.Login}
}

func (s *Service) sign(name string, builder *jwt.Builder, expiry time.Time) (*http.Cookie, error) {
	expiry = expiry.UTC().Truncate(time.Second)
	token, err := builder.Audience([]string{name}).Expiration(expiry).Build()
	if err != nil {
		return nil, fmt.Errorf("build session credential: %w", err)
	}
	signed, err := jwt.Sign(token, jwt.WithKey(jwa.HS256(), s.key))
	if err != nil {
		return nil, fmt.Errorf("sign session credential: %w", err)
	}
	if len(signed) > maxCookieLength {
		return nil, fmt.Errorf("session credential exceeds cookie size limit")
	}
	return cookie(name, string(signed), expiry, 0), nil
}

func (s *Service) readCookie(r *http.Request, name string) (jwt.Token, error) {
	cookies := r.CookiesNamed(name)
	if len(cookies) != 1 || len(cookies[0].Value) > maxCookieLength {
		return nil, ErrUnauthorized
	}
	token, err := jwt.ParseString(cookies[0].Value, jwt.WithKey(jwa.HS256(), s.key),
		jwt.WithAudience(name), jwt.WithRequiredClaim(jwt.ExpirationKey), jwt.WithClock(jwt.ClockFunc(s.now)))
	if err != nil {
		return nil, ErrUnauthorized
	}
	return token, nil
}

// Read validates the session cookie and its absolute lifetime on any replica.
func (s *Service) Read(r *http.Request) (Session, error) {
	token, err := s.readCookie(r, SessionCookie)
	if err != nil {
		return Session{}, err
	}
	subject, _ := token.Subject()
	userID, err := strconv.ParseInt(subject, 10, 64)
	login, _ := jwt.Get[string](token, loginClaim)
	expiresAt, _ := token.Expiration()
	if err != nil || userID <= 0 || login == "" {
		return Session{}, ErrUnauthorized
	}
	return Session{UserID: userID, Login: login, ExpiresAt: expiresAt}, nil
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
