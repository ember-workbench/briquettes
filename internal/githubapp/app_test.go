package githubapp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-github/v93/github"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testKey(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func TestInstallationUsesAuthenticatedSDK(t *testing.T) {
	app, err := newApp(123, testKey(t), roundTripFunc(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "https://api.github.com/app/installations/42", r.URL.String())
		require.True(t, strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "))
		require.Len(t, strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "."), 3)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":42,"account":{"login":"ember-workbench"},"repository_selection":"selected"}`)), Header: make(http.Header)}, nil
	}))
	require.NoError(t, err)
	got, err := app.GetInstallation(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, Installation{ID: 42, Account: "ember-workbench", RepositorySelection: "selected"}, got)
}

func TestInstallationFailures(t *testing.T) {
	key := testKey(t)
	for _, tt := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing", 404, `{"message":"upstream-secret"}`},
		{"unauthorized", 401, `{"message":"upstream-secret"}`},
		{"rate limited", 429, `{"message":"upstream-secret"}`},
		{"redirect", 302, "upstream-secret"},
		{"invalid JSON", 200, `{"secret":"upstream-secret"`},
		{"incomplete", 200, `{"id":42}`},
		{"wrong installation", 200, `{"id":43,"account":{"login":"other"},"repository_selection":"all"}`},
		{"oversized", 200, strings.Repeat(" ", 64*1024+1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			app, err := newApp(123, key, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "api.github.com", r.URL.Host)
				return &http.Response{StatusCode: tt.status, Header: http.Header{"Location": {"https://other.example/"}}, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			}))
			require.NoError(t, err)
			_, err = app.GetInstallation(t.Context(), 42)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "upstream-secret")
			require.Equal(t, 1, calls)
			if tt.status == 404 {
				require.ErrorIs(t, err, ErrNotFound)
			}
			if tt.status == 401 || tt.status == 404 {
				var upstream *github.ErrorResponse
				require.ErrorAs(t, err, &upstream)
				require.Equal(t, "upstream-secret", upstream.Message)
			}
		})
	}
	app, err := newApp(123, key, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = app.GetInstallation(ctx, 42)
	require.ErrorIs(t, err, context.Canceled)
	_, err = app.GetInstallation(t.Context(), 0)
	require.ErrorContains(t, err, "positive")
}
