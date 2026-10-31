package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type workerSettings struct {
	Queue          string   `json:"queue"`
	Revision       string   `json:"revision"`
	WorkspaceGroup string   `json:"workspace_group,omitempty"`
	Operations     []string `json:"operations"`
}

type factoryConfig struct {
	Harnesses      map[string]agentconfig.Harness   `json:"harnesses,omitempty"`
	Agents         map[string]agentconfig.Agent     `json:"agents,omitempty"`
	ModelProviders map[string]agentconfig.Provider  `json:"model_providers,omitempty"`
	MCPServers     map[string]agentconfig.MCPServer `json:"mcp_servers,omitempty"`
	SchemaVersion  int                              `json:"schema_version"`
	Repositories   map[string]RepositoryConfig      `json:"repositories"`
	Workers        map[string]workerSettings        `json:"workers"`
}

func loadFactory(path string, registry *steps.Registry) (factoryConfig, map[string]definition.WorkerDescriptor, error) {
	var f factoryConfig
	data, err := readWithin(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return f, nil, fmt.Errorf("read factory configuration: %w", err)
	}
	if err := definition.DecodeYAML(data, &f); err != nil {
		return f, nil, err
	}
	if f.SchemaVersion != CatalogSchemaVersion {
		return f, nil, fmt.Errorf("invalid factory schema version")
	}
	workers := make(map[string]definition.WorkerDescriptor, len(f.Workers))
	for id, w := range f.Workers {
		workers[id] = definition.WorkerDescriptor{ID: id, Queue: w.Queue, Revision: w.Revision, WorkspaceGroup: w.WorkspaceGroup, Operations: w.Operations}
	}
	if err := validateWorkerCatalog(workers, registry); err != nil {
		return f, nil, err
	}
	for name, provider := range f.ModelProviders {
		if err := agentconfig.ValidateName(name); err != nil {
			return f, nil, err
		}
		if err := provider.Validate(); err != nil {
			return f, nil, fmt.Errorf("provider %s: %w", name, err)
		}
	}
	for name, server := range f.MCPServers {
		if err := agentconfig.ValidateName(name); err != nil {
			return f, nil, err
		}
		if err := server.Validate(); err != nil {
			return f, nil, fmt.Errorf("MCP server %s: %w", name, err)
		}
	}
	for name, harness := range f.Harnesses {
		if err := agentconfig.ValidateName(name); err != nil {
			return f, nil, err
		}
		if err := harness.Validate(f.MCPServers); err != nil {
			return f, nil, fmt.Errorf("harness %s: %w", name, err)
		}
	}
	for name, agent := range f.Agents {
		if err := agentconfig.ValidateName(name); err != nil {
			return f, nil, err
		}
		harness, ok := f.Harnesses[agent.Harness]
		if !ok {
			return f, nil, fmt.Errorf("agent %s: unknown harness %q", name, agent.Harness)
		}
		if _, err := agentconfig.Resolve(agent, harness, nil, f.ModelProviders, f.MCPServers); err != nil {
			return f, nil, fmt.Errorf("agent %s: %w", name, err)
		}
	}
	return f, workers, nil
}

// LoadFactoryWorkers lets worker processes load capabilities without workflow files.
func LoadFactoryWorkers(path string, registry *steps.Registry) (map[string]definition.WorkerDescriptor, error) {
	_, workers, err := loadFactory(path, registry)
	return workers, err
}

// Load reads strict factory/template configuration and validates it against registered steps.
func Load(path, workflowDir string, registry *steps.Registry) (*Catalog, error) {
	if registry == nil {
		return nil, fmt.Errorf("step registry is not configured")
	}
	f, workers, err := loadFactory(path, registry)
	if err != nil {
		return nil, err
	}
	c := &Catalog{registry: registry, harnesses: f.Harnesses, agents: f.Agents, providers: f.ModelProviders, servers: f.MCPServers, repositories: f.Repositories, workers: workers, workflows: map[string]definition.Definition{}}
	entries, err := os.ReadDir(workflowDir)
	if err != nil {
		return nil, fmt.Errorf("read workflow directory: %w", err)
	}
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (ext != YAMLExtension && ext != ShortYAMLExtension) {
			continue
		}
		// A projected ConfigMap's main config may share the directory in tests.
		if filepath.Clean(filepath.Join(workflowDir, entry.Name())) == filepath.Clean(path) {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ext)
		if !definition.ValidName(id) {
			return nil, fmt.Errorf("invalid workflow ID %q", id)
		}
		if _, exists := c.workflows[id]; exists {
			return nil, fmt.Errorf("duplicate workflow %q", id)
		}
		data, err := readWithin(workflowDir, entry.Name())
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err := definition.DecodeYAML(data, &fields); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		if _, exists := fields["name"]; exists {
			return nil, fmt.Errorf("workflow %s: name is supplied by filename", id)
		}
		fields["name"], _ = json.Marshal(id)
		data, err = json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		d, err := definition.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		if err := definition.Validate(d, workers, registry); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		if _, err := c.resolveAgents(d); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}

		c.workflows[id] = d
	}
	if len(c.workflows) == 0 {
		return nil, fmt.Errorf("workflow catalog is empty")
	}
	for id, r := range c.repositories {
		if !definition.ValidName(id) {
			return nil, fmt.Errorf("invalid repository ID %q", id)
		}
		if err := definition.ValidateLocator("repository", r.URL, r.BaseBranch); err != nil {
			return nil, fmt.Errorf("repository %s: %w", id, err)
		}
		for name, workflow := range r.Workflows {
			d, ok := c.workflows[workflow.Template]
			if !definition.ValidName(name) || !ok {
				return nil, fmt.Errorf("repository %s: invalid workflow %q or unknown template %q", id, name, workflow.Template)
			}
			for stepID := range workflow.Instructions {
				found := false
				for _, step := range d.Steps {
					if step.ID == stepID {
						descriptor, err := registry.Resolve(step.Type)
						if err != nil {
							return nil, err
						}
						found = descriptor.ApplyInstructions != nil
						break
					}
				}
				if !found {
					return nil, fmt.Errorf("repository %s workflow %s: step %q does not support instruction overrides", id, name, stepID)
				}
			}
		}
		r.ID = id
		c.repositories[id] = r
	}
	data, err := json.Marshal(struct {
		Factory   factoryConfig
		Workflows map[string]definition.Definition
	}{f, c.workflows})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	c.digest = hex.EncodeToString(sum[:])
	return c, nil
}
