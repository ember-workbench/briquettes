package github

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
)

func TestGitHubSignInAndCrossReplicaSession(t *testing.T) {
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	key := make([]byte, 32)
	cfg := Config{Origin: "https://briquettes.example", Organization: "example", Team: "users",
		ClientID: "client-id", ClientSecret: "test-client-secret", SigningKey: key, Lifetime: 45 * time.Minute}
	var recorded []actors.Actor
	record := func(_ context.Context, a actors.Actor) error { recorded = append(recorded, a); return nil }
	first, err := New(cfg, record)
	require.NoError(t, err)
	first.now = func() time.Time { return now }
	second, err := New(cfg, record)
	require.NoError(t, err)
	second.now = first.now

	authorizeURL, flow, err := first.Begin("/work-items/work-1/conversations/context-1")
	require.NoError(t, err)
	authorize, err := url.Parse(authorizeURL)
	require.NoError(t, err)
	query := authorize.Query()
	require.Equal(t, "https://briquettes.example/api/auth/github/callback", query.Get("redirect_uri"))
	require.Equal(t, "S256", query.Get("code_challenge_method"))
	require.True(t, flow.Secure && flow.HttpOnly)

	var inherited atomic.Bool
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/exchange":
			verifier := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.FormValue("code") != "provider-code" || base64.RawURLEncoding.EncodeToString(verifier[:]) != query.Get("code_challenge") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprint(w, `{"access_token":"fixture-token","token_type":"bearer"}`)
		case "/user", "/orgs/example/teams/users/members":
			if !strings.EqualFold(r.Header.Get("Authorization"), "Bearer fixture-token") || r.Header.Get("X-GitHub-Api-Version") != "2026-03-10" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Path == "/user" {
				_, _ = fmt.Fprint(w, `{"id":42,"login":"user"}`)
			} else {
				_, _ = fmt.Fprintf(w, `[{"id":42,"inherited":%t}]`, inherited.Load())
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(github.Close)
	second.apiURL, second.oauth.Endpoint.TokenURL = github.URL, github.URL+"/exchange"
	request := httptest.NewRequest(http.MethodGet, cfg.Origin+CallbackPath, nil)
	request.AddCookie(flow)
	_, _, err = second.Finish(t.Context(), request, "provider-code", "different-state")
	require.ErrorIs(t, err, ErrUnauthorized)
	destination, cookie, err := second.Finish(t.Context(), request, "provider-code", query.Get("state"))
	require.NoError(t, err)
	require.Equal(t, "/work-items/work-1/conversations/context-1", destination)
	require.True(t, cookie.Secure && cookie.HttpOnly)
	require.NotContains(t, cookie.Value, "fixture-token")
	signedRequest := httptest.NewRequest(http.MethodGet, cfg.Origin+"/api/work-items", nil)
	signedRequest.AddCookie(cookie)
	session, err := first.Read(signedRequest)
	require.NoError(t, err)
	require.Equal(t, int64(42), session.UserID)
	require.Equal(t, now.Add(45*time.Minute), session.ExpiresAt)

	otherKey := cfg
	otherKey.SigningKey = bytes.Repeat([]byte{1}, len(key))
	otherReplica, err := New(otherKey, record)
	require.NoError(t, err)
	otherReplica.now = first.now
	_, err = otherReplica.Read(signedRequest)
	require.ErrorIs(t, err, ErrUnauthorized)

	challengeAsSession := httptest.NewRequest(http.MethodGet, cfg.Origin+"/api/work-items", nil)
	challengeAsSession.AddCookie(&http.Cookie{Name: "__Host-briquettes-session", Value: flow.Value})
	_, err = first.readCookie(challengeAsSession, SessionCookie)
	require.ErrorIs(t, err, ErrUnauthorized, "the challenge token must fail at the session audience check")

	sessionAsChallenge := httptest.NewRequest(http.MethodGet, cfg.Origin+CallbackPath, nil)
	sessionAsChallenge.AddCookie(&http.Cookie{Name: "__Host-briquettes-login", Value: cookie.Value})
	_, err = first.readCookie(sessionAsChallenge, ChallengeCookie)
	require.ErrorIs(t, err, ErrUnauthorized)

	inherited.Store(true)
	_, _, err = second.Finish(t.Context(), request, "provider-code", query.Get("state"))
	require.ErrorIs(t, err, ErrForbidden)
	require.Equal(t, []actors.Actor{{Issuer: "https://github.com", ID: "42", Name: "user"}}, recorded)
	now = session.ExpiresAt
	_, err = first.Read(signedRequest)
	require.ErrorIs(t, err, ErrUnauthorized)
}

func TestReturnToAllowsWorkspacePathsOnly(t *testing.T) {
	for _, value := range []string{"https://example.org", "//example.org", "/%2Fexample.org", "/%5cexample.org", "/api/auth/github/login"} {
		require.Equal(t, "/", ReturnTo(value))
	}
	require.Equal(t, "/work-items/item-7", ReturnTo("/work-items/item-7"))
}
