package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Configuration is the worker's composition root. Public descriptors never
// carry the private environment/native configuration loaded here.
type configuration struct {
	Descriptor contracts.WorkerDescriptor
	Workspaces *workspace.Manager
	Artifacts  *artifact.Store
	Git        *gitops.Activities
	Agent      *agent.Activities
	GitHub     *githubci.Activities
	PR         *githubpr.Activities
}

const envWorkerID = "WORKER_ID"

func loadConfig() (configuration, error) {
	var c configuration
	id := os.Getenv(envWorkerID)
	if id == "" {
		return c, fmt.Errorf("%s is required", envWorkerID)
	}
	workers, err := definition.LoadWorkers(setting(definition.EnvWorkerDirectory, definition.DefaultWorkerDir))
	if err != nil {
		return c, err
	}
	descriptor, ok := workers[id]
	if !ok {
		return c, fmt.Errorf("unknown worker %q", id)
	}
	c.Descriptor = descriptor
	c.Artifacts, err = artifact.New(setting(artifact.EnvDirectory, artifact.DefaultDirectory))
	if err != nil {
		return c, err
	}
	needsWorkspace := false
	for _, operation := range descriptor.Operations {
		switch operation {
		case contracts.OperationAgent:
			needsWorkspace = true
		case contracts.OperationInspectCI, contracts.OperationCreatePR:
		default:
			return c, fmt.Errorf("unknown worker operation %s", operation)
		}
	}
	if needsWorkspace {
		c.Workspaces, err = workspace.New(setting(workspace.EnvRoot, workspace.DefaultRoot), descriptor.WorkspaceOwner)
		if err != nil {
			return c, err
		}
		c.Git = &gitops.Activities{Workspaces: c.Workspaces, Artifacts: c.Artifacts, AuthorName: os.Getenv(gitops.EnvAuthorName), AuthorEmail: os.Getenv(gitops.EnvAuthorEmail)}
	}
	if slices.Contains(descriptor.Operations, contracts.OperationAgent) {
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
		c.Agent = &agent.Activities{Checkouts: c.Git, Harness: briquettes, Workspaces: c.Workspaces, Artifacts: c.Artifacts}
	}
	if slices.Contains(descriptor.Operations, contracts.OperationInspectCI) {
		c.GitHub = &githubci.Activities{Client: &githubci.Client{Command: githubci.CLI{Binary: os.Getenv(githubci.EnvCommand)}}, Artifacts: c.Artifacts}
	}
	if slices.Contains(descriptor.Operations, contracts.OperationCreatePR) {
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
