// workspace-manager polls only workspace management activities. It never runs a
// business activity, selects business workers, or accesses a Kubernetes API.
package main

import (
	"log/slog"
	"os"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspacemanager"
	"github.com/ember-workbench/briquettes/pkg/rsync"
)

const (
	envStoreRoot         = "WORKSPACE_STORE_ROOT"
	envSSHKeyFile        = "WORKSPACE_SSH_KEY_FILE"
	envSSHKnownHosts     = "WORKSPACE_SSH_KNOWN_HOSTS_FILE"
	envSSHPort           = "WORKSPACE_SSH_PORT"
	defaultStoreRoot     = "/workspace-store"
	defaultSSHKeyFile    = "/workspace-ssh-client/id_ed25519"
	defaultSSHKnownHosts = "/workspace-ssh-client/known_hosts"
	managerConcurrency   = 1
)

func loadConfig() workspacemanager.Config {
	return workspacemanager.Config{Root: setting(envStoreRoot, defaultStoreRoot), Transfer: rsync.Client{KeyFile: setting(envSSHKeyFile, defaultSSHKeyFile), KnownHosts: setting(envSSHKnownHosts, defaultSSHKnownHosts), Port: os.Getenv(envSSHPort)}}
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	logging.Configure(os.Stdout, "workspace-manager")
	if err := run(); err != nil {
		slog.Error("workspace manager stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	config := loadConfig()
	manager, err := workspacemanager.New(config)
	if err != nil {
		return err
	}
	connection, err := client.Dial(temporalconfig.Options())
	if err != nil {
		return err
	}
	defer connection.Close()
	host := worker.New(connection, workspaceflow.ManagerQueue, worker.Options{MaxConcurrentActivityExecutionSize: managerConcurrency, MaxHeartbeatThrottleInterval: workspacemanager.HeartbeatInterval})
	host.RegisterActivityWithOptions(manager.Setup, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	host.RegisterActivityWithOptions(manager.Save, activity.RegisterOptions{Name: workspaceflow.SaveActivity})
	host.RegisterActivityWithOptions(manager.Cleanup, activity.RegisterOptions{Name: workspaceflow.CleanupActivity})
	slog.Info("starting workspace manager", "task_queue", workspaceflow.ManagerQueue)
	return host.Run(worker.InterruptCh())
}
