package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2/memstore"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/auth/github"
)

func TestMachineWebhooksRequiresSeparateHTTPSOrigin(t *testing.T) {
	store := memstore.NewWithCleanupInterval(0)
	browser, err := github.New(github.Config{
		Origin: "https://Briquettes.Example:443/", Organization: "example", Team: "users",
		ClientID: "client-id", ClientSecret: "fixture-secret", Lifetime: time.Hour, IdleTimeout: time.Minute,
	}, func(context.Context, actors.Actor) error { return nil }, store, store)
	require.NoError(t, err)
	for _, origin := range []string{"https://briquettes.example", "https://BRIQUETTES.EXAMPLE:443", "https://briquettes.example:0443/"} {
		_, err := machineWebhooks(origin, browser.Origin())
		require.ErrorContains(t, err, "separate internal HTTPS origin", origin)
	}
	for _, origin := range []string{"http://machine.example", "https://machine.example/mcp", "https://machine.example:65536"} {
		_, err := machineWebhooks(origin, browser.Origin())
		require.ErrorContains(t, err, "BRIQUETTES_WEBHOOK_BASE_URL", origin)
	}
	webhooks, err := machineWebhooks("https://BRIQUETTES.EXAMPLE:8443/", browser.Origin())
	require.NoError(t, err)
	require.Equal(t, "https://briquettes.example:8443/api/work-items/item-1/delegations/request-1/responses", webhooks.URL("item-1", "request-1"))
}

func TestShutdownCancelsAndJoinsRequestHandlers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered := make(chan struct{})
	finished := make(chan struct{})
	s := &http.Server{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done(); close(finished) })}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, s, listener) }()
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		client := &http.Client{Timeout: time.Second}
		response, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			_ = response.Body.Close()
		}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("request did not enter")
	}
	cancel()
	require.NoError(t, <-done)
	select {
	case <-finished:
	default:
		t.Fatal("server returned before handler stopped")
	}
	<-requestDone
}

func TestMachineBindFailureReleasesBrowserAddress(t *testing.T) {
	machine, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, machine.Close()) })

	browser, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	browserAddress := browser.Addr().String()
	require.NoError(t, browser.Close())

	err = serveHTTP(t.Context(), &http.Server{Addr: browserAddress}, &http.Server{Addr: machine.Addr().String()})
	var bindError *net.OpError
	require.ErrorAs(t, err, &bindError)
	require.Equal(t, "listen", bindError.Op)
	require.Equal(t, machine.Addr().String(), bindError.Addr.String())

	rebound, err := net.Listen("tcp", browserAddress)
	require.NoError(t, err, "browser address must be available again")
	require.NoError(t, rebound.Close())
}
