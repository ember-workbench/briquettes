package github

import (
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

	"github.com/alexedwards/scs/v2/memstore"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
)

func TestGitHubSignInAndCrossReplicaSession(t *testing.T) {
	cfg := Config{Origin: "https://briquettes.example", Organization: "example", Team: "users",
		ClientID: "client-id", ClientSecret: "test-client-secret", Lifetime: 45 * time.Minute, IdleTimeout: 30 * time.Minute}
	var recorded []actors.Actor
	store := memstore.NewWithCleanupInterval(0)
	record := func(_ context.Context, a actors.Actor) error { recorded = append(recorded, a); return nil }
	first, err := New(cfg, record, store, store)
	require.NoError(t, err)
	second, err := New(cfg, record, store, store)
	require.NoError(t, err)

	var expectedChallenge atomic.Value
	begin := func() (*http.Request, string, *http.Cookie) {
		authorizeURL, flow, err := first.Begin(t.Context(), "/work-items/work-1/conversations/context-1")
		require.NoError(t, err)
		authorize, err := url.Parse(authorizeURL)
		require.NoError(t, err)
		query := authorize.Query()
		require.Equal(t, "https://briquettes.example/api/auth/github/callback", query.Get("redirect_uri"))
		require.Equal(t, "S256", query.Get("code_challenge_method"))
		require.True(t, flow.Secure && flow.HttpOnly)
		expectedChallenge.Store(query.Get("code_challenge"))
		request := httptest.NewRequest(http.MethodGet, cfg.Origin+CallbackPath, nil)
		request.AddCookie(flow)
		return request, query.Get("state"), flow
	}
	request, state, flow := begin()

	var inherited atomic.Bool
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/exchange":
			verifier := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.FormValue("code") != "provider-code" || base64.RawURLEncoding.EncodeToString(verifier[:]) != expectedChallenge.Load().(string) {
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
	challengeAsSession := httptest.NewRequest(http.MethodGet, cfg.Origin+"/api/work-items", nil)
	challengeAsSession.AddCookie(&http.Cookie{Name: "__Host-briquettes-session", Value: flow.Value})
	_, _, err = first.ReadCredential(challengeAsSession)
	require.ErrorIs(t, err, ErrUnauthorized)

	_, _, err = second.Finish(t.Context(), request, "provider-code", "different-state")
	require.ErrorIs(t, err, ErrUnauthorized)
	destination, cookie, err := second.Finish(t.Context(), request, "provider-code", state)
	require.NoError(t, err)
	require.Equal(t, "/work-items/work-1/conversations/context-1", destination)
	require.True(t, cookie.Secure && cookie.HttpOnly)
	require.NotContains(t, cookie.Value, "fixture-token")
	_, found, err := store.Find(cookie.Value)
	require.NoError(t, err)
	require.False(t, found, "the raw browser token must not be stored")
	require.WithinDuration(t, time.Now().Add(45*time.Minute), cookie.Expires, time.Second)
	_, _, err = second.Finish(t.Context(), request, "provider-code", state)
	require.ErrorIs(t, err, ErrUnauthorized, "the challenge can only be used once")

	sessionRequest := httptest.NewRequest(http.MethodGet, cfg.Origin+"/api/work-items", nil)
	sessionRequest.AddCookie(cookie)
	ctx, credential, err := first.ReadCredential(sessionRequest)
	require.NoError(t, err)
	session, err := first.Authorize(ctx, credential, false)
	require.NoError(t, err)
	require.Equal(t, int64(42), session.UserID)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), session.ExpiresAt, time.Second)

	// Another replica can inspect and renew the same session without a new cookie.
	ctx, credential, err = second.ReadCredential(sessionRequest)
	require.NoError(t, err)
	inspected, err := second.Authorize(ctx, credential, false)
	require.NoError(t, err)
	require.True(t, inspected.ExpiresAt.Equal(session.ExpiresAt))
	renewed, err := second.Authorize(ctx, credential, true)
	require.NoError(t, err)
	require.True(t, renewed.ExpiresAt.After(session.ExpiresAt))
	require.True(t, renewed.ExpiresAt.Before(cookie.Expires))

	// Exercise SCS's absolute cap without waiting for a workday to pass.
	absolute := time.Now().Add(5 * time.Minute).UTC()
	second.sessions.SetDeadline(ctx, absolute)
	rememberIdleDeadline(second.sessions, ctx)
	_, _, err = second.sessions.Commit(ctx)
	require.NoError(t, err)
	ctx, credential, err = first.ReadCredential(sessionRequest)
	require.NoError(t, err)
	session, err = first.Authorize(ctx, credential, true)
	require.NoError(t, err)
	require.True(t, session.ExpiresAt.Equal(absolute))

	sessionAsChallenge := httptest.NewRequest(http.MethodGet, cfg.Origin+CallbackPath, nil)
	sessionAsChallenge.AddCookie(&http.Cookie{Name: "__Host-briquettes-login", Value: cookie.Value})
	_, _, err = second.Finish(t.Context(), sessionAsChallenge, "provider-code", state)
	require.ErrorIs(t, err, ErrUnauthorized)

	inherited.Store(true)
	request, state, _ = begin()
	_, _, err = second.Finish(t.Context(), request, "provider-code", state)
	require.ErrorIs(t, err, ErrForbidden)
	require.Equal(t, []actors.Actor{{Issuer: "https://github.com", ID: "42", Name: "user"}}, recorded)

	require.NoError(t, first.End(ctx))
	_, _, err = second.ReadCredential(sessionRequest)
	require.ErrorIs(t, err, ErrUnauthorized)
}

func TestReturnToAllowsWorkspacePathsOnly(t *testing.T) {
	for _, value := range []string{"https://example.org", "//example.org", "/%2Fexample.org", "/%5cexample.org", "/api/auth/github/login"} {
		require.Equal(t, "/", ReturnTo(value))
	}
	require.Equal(t, "/work-items/item-7", ReturnTo("/work-items/item-7"))
}
