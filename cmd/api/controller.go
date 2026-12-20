package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/go-logr/logr"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentadapter "github.com/ember-workbench/briquettes/internal/agents/kagent"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/postgres"
)

const envCatalogueLease = "BRIQUETTES_CATALOGUE_LEASE"

func runController(ctx context.Context, url string) error {
	namespace := os.Getenv(envNamespace)
	if !config.ValidNamespace(namespace) {
		return fmt.Errorf("invalid controller namespace in %s", envNamespace)
	}
	ctrl.SetLogger(logr.FromSlogHandler(slog.Default().Handler()))
	options, err := agentadapter.Options(namespace, os.Getenv(envCatalogueLease))
	if err != nil {
		return err
	}
	cluster, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("load controller credentials: %w", err)
	}
	mgr, err := ctrl.NewManager(cluster, options)
	if err != nil {
		return fmt.Errorf("create catalogue manager: %w", err)
	}
	pool, err := postgres.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	control, err := kagent.NewControlAPI(os.Getenv(envKagent))
	if err != nil {
		return fmt.Errorf("configure discovery: %w", err)
	}
	defer control.Close()
	conn, err := control.Conn()
	if err != nil {
		return fmt.Errorf("connect discovery: %w", err)
	}
	repo := agentdb.NewRepository(pool)
	inventory := agentdb.NewQueries(pool)
	service := agents.NewService(namespace, repo, postgres.NewTransactions(pool))
	if err := agentadapter.Register(mgr, namespace, inventory, service, apiv1.NewToolServiceClient(conn)); err != nil {
		return fmt.Errorf("register catalogue watches: %w", err)
	}
	return mgr.Start(ctx)
}
