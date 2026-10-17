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

func loadConfig() (configuration, error) {
	var c configuration
	file := os.Getenv("WORKER_DESCRIPTOR_FILE")
	if file == "" {
		return c, fmt.Errorf("WORKER_DESCRIPTOR_FILE is required")
	}
	descriptor, err := definition.LoadWorker(file)
	if err != nil {
		return c, err
	}
	c.Descriptor = descriptor
	c.Artifacts, err = artifact.New(setting("ARTIFACT_DIR", "output/artifacts"))
	if err != nil {
		return c, err
	}
	needsWorkspace := false
	for _, operation := range descriptor.Operations {
		switch operation {
		case "workspace.prepare", "git.commit", "git.push", "patch.export", "agent.run":
			needsWorkspace = true
		case "github.ci.inspect", "github.pr.create":
		default:
			return c, fmt.Errorf("unknown worker operation %s", operation)
		}
	}
	if needsWorkspace {
		c.Workspaces, err = workspace.New(setting("WORKSPACE_ROOT", "output/workspaces"), descriptor.WorkspaceOwner)
		if err != nil {
			return c, err
		}
		c.Git = &gitops.Activities{Workspaces: c.Workspaces, Artifacts: c.Artifacts, AuthorName: os.Getenv("GIT_AUTHOR_NAME"), AuthorEmail: os.Getenv("GIT_AUTHOR_EMAIL")}
	}
	if slices.Contains(descriptor.Operations, "agent.run") {
		file := os.Getenv("PERSONA_FILE")
		if file == "" {
			return c, fmt.Errorf("PERSONA_FILE is required for an agent worker")
		}
		persona, err := definition.LoadPersona(file)
		if err != nil {
			return c, err
		}
		if persona.ID != descriptor.WorkspaceOwner || !slices.Contains(descriptor.Personas, persona.ID) {
			return c, fmt.Errorf("persona does not match worker workspace owner")
		}
		native, err := harness.LoadConfig()
		if err != nil {
			return c, err
		}
		native.NativeConfigDir = os.Getenv("AGENT_NATIVE_CONFIG_DIR")
		native.PassEnv = strings.FieldsFunc(os.Getenv("AGENT_PASS_ENV"), func(r rune) bool { return r == ',' || r == ' ' })
		native.Command = os.Getenv("AGENT_COMMAND")
		briquettes, err := harness.New(native)
		if err != nil {
			return c, err
		}
		c.Agent = &agent.Activities{Committer: c.Git, Harness: briquettes, Workspaces: c.Workspaces, Artifacts: c.Artifacts, Persona: persona, Candidates: gitops.Materializer{}}
	}
	if slices.Contains(descriptor.Operations, "github.ci.inspect") {
		c.GitHub = &githubci.Activities{Client: &githubci.Client{Command: githubci.CLI{Binary: os.Getenv("GH_COMMAND")}}, Artifacts: c.Artifacts}
	}
	if slices.Contains(descriptor.Operations, "github.pr.create") {
		c.PR = &githubpr.Activities{Command: githubci.CLI{Binary: os.Getenv("GH_COMMAND")}}
	}
	return c, nil
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
