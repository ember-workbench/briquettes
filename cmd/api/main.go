// api exposes HTTP/A2A ingress and translates job operations into Temporal calls.
// It does not register or execute workflows or activities.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/software-factory/internal/api"

	"go.temporal.io/sdk/client"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	address := os.Getenv("TEMPORAL_ADDRESS")
	if address == "" {
		address = "localhost:7233"
	}
	temporalClient, err := client.Dial(client.Options{HostPort: address})
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	return serveHTTP(&api.TemporalJobs{Client: temporalClient})
}

func serveHTTP(jobs *api.TemporalJobs) error {
	publicURL := os.Getenv("PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8000"
	}
	server := &http.Server{
		Addr: ":8000",
		Handler: api.NewHandler(jobs, api.Config{
			PublicURL: publicURL,
			DataDir:   "/data/jobs",
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("HTTP shutdown failed", "error", err)
		}
	}()

	slog.Info("starting API", "address", server.Addr)
	err := server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
