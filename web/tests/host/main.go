// Command host serves the production web handler for local browser verification.
// Closing stdin shuts down the fixture server and all owned connections.
package main

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/webui"
	"github.com/ember-workbench/briquettes/tests/fixtures/briquetteshttp"
)

const fixtureStreamPath = "/api/a2a"

type unusedWorkItems struct {
	server.Commands
	server.Queries
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	shutdown := make(chan struct{})
	mux := http.NewServeMux()
	mux.Handle("/", webui.New(os.DirFS("web/dist")))
	work := unusedWorkItems{}
	signIn, err := server.New(nil, server.Options{
		Commands: work, Queries: work, Surface: server.BrowserSurface, Browser: briquetteshttp.Browser{},
	})
	if err != nil {
		slog.Error("configure sign-in fixture", "error", err)
		os.Exit(1)
	}
	mux.Handle("/sign-in", signIn)
	mux.HandleFunc("POST "+fixtureStreamPath, func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, "read fixture request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		if _, err := fmt.Fprint(w, "data: {\"fixture\":\"first-event\"}\n\n"); err != nil {
			slog.ErrorContext(r.Context(), "write fixture event", "error", err)
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			slog.ErrorContext(r.Context(), "flush fixture event", "error", err)
			return
		}
		select {
		case <-r.Context().Done():
		case <-shutdown:
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer close(shutdown)
	if _, err := fmt.Fprintln(os.Stdout, server.URL); err != nil {
		slog.Error("publish fixture server address", "error", err)
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Scan()
	if err := scanner.Err(); err != nil {
		slog.Error("read fixture host control", "error", err)
	}
}
