// Command api hosts Briquettes's HTTP endpoints and its Temporal worker in one process.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/buildinfo"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	"github.com/ember-workbench/briquettes/internal/webui"
)

const (
	serviceName   = "briquettes"
	listenNetwork = "tcp"
	logAddress    = "address"
	logVersion    = "version"
	logRevision   = "revision"

	shutdownTimeout      = 5 * time.Second
	headerTimeout        = 5 * time.Second
	defaultListenAddress = ":8000"
	defaultConfigPath    = "config/briquettes.yaml"
	envConfig            = "BRIQUETTES_CONFIG"
	envListen            = "BRIQUETTES_LISTEN_ADDRESS"
	envKagent            = "KAGENT_URL"
	envWebhookBase       = "BRIQUETTES_WEBHOOK_BASE_URL"
)

func main() {
	logging.Configure(os.Stdout, serviceName)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.ErrorContext(ctx, "Briquettes stopped", logging.Error, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	file, err := os.Open(setting(envConfig, defaultConfigPath))
	if err != nil {
		return err
	}
	cfg, loadErr := config.Load(file)
	closeErr := file.Close()
	if err := errors.Join(loadErr, closeErr); err != nil {
		return err
	}
	remote, err := kagent.New(os.Getenv(envKagent))
	if err != nil {
		return fmt.Errorf("%s: %w", envKagent, err)
	}
	defer remote.Close()
	temporalClient, err := client.DialContext(ctx, temporalconfig.Options())
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	webhooks, err := kagent.NewResponseWebhooks(os.Getenv(envWebhookBase))
	if err != nil {
		return fmt.Errorf("%s: %w", envWebhookBase, err)
	}
	w := worker.New(temporalClient, coordination.TaskQueue, worker.Options{WorkerStopTimeout: shutdownTimeout})
	service := &coordination.Service{Client: temporalClient, Config: cfg, Remote: remote}
	coordination.Register(w, remote, webhooks)
	coordination.RegisterSandbox(w, remote, remote)
	if err := w.Start(); err != nil {
		return err
	}
	defer w.Stop()
	chats := &conversations.Service{Provider: &kagent.ConversationProvider{Client: remote, Foreman: cfg.Foreman}, Items: service}
	agent := server.NewAgentHandler(&kagent.TaskGateway{Client: remote, Foreman: cfg.Foreman, Scope: chats})
	handler, err := server.New(
		service,
		mcpserver.New(service, &sandboxes.Service{Runtime: remote, Resolver: service}),
		server.Options{
			Agent:         agent,
			Conversations: chats,
			Canceler:      service,
			UI:            webui.New(os.DirFS(webui.DefaultDirectory)),
		},
	)
	if err != nil {
		return err
	}
	httpServer := &http.Server{Addr: setting(envListen, defaultListenAddress), Handler: handler, ReadHeaderTimeout: headerTimeout}
	listener, err := net.Listen(listenNetwork, httpServer.Addr)
	if err != nil {
		return err
	}
	build := buildinfo.Current()
	slog.InfoContext(ctx, "Briquettes started", logAddress, listener.Addr().String(), logVersion, build.Version, logRevision, build.Revision)
	return serve(ctx, httpServer, listener)
}

func serve(ctx context.Context, s *http.Server, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.BaseContext = func(net.Listener) context.Context { return ctx }
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		err := s.Shutdown(shutdown)
		if err != nil {
			err = errors.Join(err, s.Close())
		}
		stopped <- err
	}()
	err := s.Serve(listener)
	cancel()
	shutdownErr := <-stopped
	if errors.Is(err, http.ErrServerClosed) {
		return shutdownErr
	}
	return errors.Join(err, shutdownErr)
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
