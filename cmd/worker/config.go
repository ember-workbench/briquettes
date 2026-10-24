package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Configuration is the worker's composition root. Public descriptors never
// carry the private environment/native configuration loaded here.
type configuration struct {
	Descriptor definition.WorkerDescriptor
	Workspaces *workspace.Manager
	Receipts   *artifact.Store
	Git        *gitops.Activities
	Agent      *agent.Activities
	GitHub     *githubci.Activities
	PR         *githubpr.Activities
	History    capture.Config
	Model      history.Model
	Publisher  *factoryclient.Client
	activities *activityLifecycle
}

const (
	envWorkerID              = "WORKER_ID"
	privateReceiptsDirectory = "receipts"
)

func loadConfig() (configuration, error) {
	var c configuration
	id := os.Getenv(envWorkerID)
	if id == "" {
		return c, fmt.Errorf("%s is required", envWorkerID)
	}
	workers, err := definition.LoadFactoryWorkers(setting(definition.EnvFactoryConfig, definition.DefaultFactoryConfig))
	if err != nil {
		return c, err
	}
	descriptor, ok := workers[id]
	if !ok {
		return c, fmt.Errorf("unknown worker %q", id)
	}
	c.Descriptor = descriptor
	needsWorkspace := false
	for _, operation := range descriptor.Operations {
		switch operation {
		case agent.Operation:
			needsWorkspace = true
		case githubci.Operation, githubpr.Operation:
		default:
			return c, fmt.Errorf("unknown worker operation %s", operation)
		}
	}
	if needsWorkspace {
		c.Receipts, err = artifact.New(setting(artifact.EnvDirectory, filepath.Join(setting(workspace.EnvRoot, workspace.DefaultRoot), privateReceiptsDirectory, descriptor.ID)))
		if err != nil {
			return c, err
		}
		c.Workspaces, err = workspace.New(setting(workspace.EnvRoot, workspace.DefaultRoot), descriptor.WorkspaceOwner)
		if err != nil {
			return c, err
		}
		c.Git = &gitops.Activities{Workspaces: c.Workspaces, Receipts: c.Receipts, Client: &gitops.Client{AuthorName: os.Getenv(gitops.EnvAuthorName), AuthorEmail: os.Getenv(gitops.EnvAuthorEmail)}}
	}
	if slices.Contains(descriptor.Operations, agent.Operation) {
		native, err := harness.LoadConfig()
		if err != nil {
			return c, err
		}
		native.NativeConfigDir = os.Getenv(harness.EnvNativeConfigDirectory)
		native.PassEnv = strings.FieldsFunc(os.Getenv(harness.EnvPassEnv), func(r rune) bool { return r == ',' || r == ' ' })
		native.Command = os.Getenv(harness.EnvCommand)
		briquettes, err := harness.New(native)
		if err != nil {
			return c, err
		}
		c.Agent = &agent.Activities{Checkouts: c.Git.Client, Harness: briquettes, Workspaces: c.Workspaces, Receipts: c.Receipts, StdoutLogger: slog.New(logging.NewHandler(slog.NewJSONHandler(os.Stdout, nil))), StderrLogger: slog.New(logging.NewHandler(slog.NewJSONHandler(os.Stderr, nil)))}
		c.History, err = capture.LoadConfig(setting(workspace.EnvRoot, workspace.DefaultRoot))
		if err != nil {
			return c, err
		}
		if os.Getenv(capture.EnvOutboxDirectory) == "" {
			c.History.Directory = filepath.Join(c.History.Directory, descriptor.ID)
		}
		if c.History.Enabled() {
			c.Publisher, err = factoryclient.New(c.History.URL, c.History.Token)
			if err != nil {
				return c, err
			}
			c.Agent.Publisher = c.Publisher
		}
		c.Model = captureModel(native)

	}
	if slices.Contains(descriptor.Operations, githubci.Operation) {
		c.GitHub = &githubci.Activities{Client: &githubci.Client{Command: githubci.CLI{Binary: os.Getenv(githubci.EnvCommand)}}}
	}
	if slices.Contains(descriptor.Operations, githubpr.Operation) {
		c.PR = &githubpr.Activities{Command: githubci.CLI{Binary: os.Getenv(githubci.EnvCommand)}}
	}
	return c, nil
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
