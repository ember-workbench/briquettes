package definition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/agentconfig"
	"github.com/ember-workbench/briquettes/internal/operations"
)

type workerSettings struct {
	Agent          *agentconfig.Worker `json:"agent,omitempty"`
	Queue          string              `json:"queue"`
	Revision       string              `json:"revision"`
	WorkspaceOwner string              `json:"workspace_owner,omitempty"`
	Operations     []string            `json:"operations"`
}

type factoryConfig struct {
	ModelProviders map[string]agentconfig.Provider  `json:"model_providers,omitempty"`
	MCPServers     map[string]agentconfig.MCPServer `json:"mcp_servers,omitempty"`
	SchemaVersion  int                              `json:"schema_version"`
	Repositories   map[string]RepositoryConfig      `json:"repositories"`
	Workers        map[string]workerSettings        `json:"workers"`
}

func loadFactory(path string) (factoryConfig, map[string]WorkerDescriptor, error) {
	var f factoryConfig
	data, err := readWithin(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return f, nil, fmt.Errorf("read factory configuration: %w", err)
	}
	if err := decode(data, &f); err != nil {
		return f, nil, err
	}
	if f.SchemaVersion != CatalogSchemaVersion {
		return f, nil, fmt.Errorf("invalid factory schema version")
	}
	workers := make(map[string]WorkerDescriptor, len(f.Workers))
	for id, w := range f.Workers {
		workers[id] = WorkerDescriptor{Agent: w.Agent, ID: id, Queue: w.Queue, Revision: w.Revision, WorkspaceOwner: w.WorkspaceOwner, Operations: w.Operations}
	}
	if err := validateWorkerCatalog(workers); err != nil {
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
	for id, w := range workers {
		if w.Agent == nil {
			continue
		}
		if !slices.Contains(w.Operations, agent.Operation) {
			return f, nil, fmt.Errorf("worker %s: agent settings require agent.run", id)
		}
		if _, err := agentconfig.Resolve(*w.Agent, nil, f.ModelProviders, f.MCPServers); err != nil {
			return f, nil, fmt.Errorf("worker %s: %w", id, err)
		}
	}
	return f, workers, nil
}

// LoadFactoryWorkers lets worker processes load capabilities without workflow files.
func LoadFactoryWorkers(path string) (map[string]WorkerDescriptor, error) {
	_, workers, err := loadFactory(path)
	return workers, err
}

func LoadCatalog(path, workflowDir string) (*Catalog, error) {
	f, workers, err := loadFactory(path)
	if err != nil {
		return nil, err
	}
	c := &Catalog{providers: f.ModelProviders, servers: f.MCPServers, repositories: f.Repositories, workers: workers, workflows: map[string]Definition{}}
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
		if !namePattern.MatchString(id) {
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
		if err := decode(data, &fields); err != nil {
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
		d, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		if err := validateDefinition(d, workers); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		if _, err := c.resolveAgents(d); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", id, err)
		}
		for _, step := range d.Steps {
			if _, exists := step.With[operations.FieldInstructionFiles]; exists {
				return nil, fmt.Errorf("workflow %s: use inline instructions instead of instruction_files", id)
			}
		}
		c.workflows[id] = d
	}
	if len(c.workflows) == 0 {
		return nil, fmt.Errorf("workflow catalog is empty")
	}
	for id, r := range c.repositories {
		if !namePattern.MatchString(id) {
			return nil, fmt.Errorf("invalid repository ID %q", id)
		}
		if err := ValidateLocator("repository", r.URL, r.BaseBranch); err != nil {
			return nil, fmt.Errorf("repository %s: %w", id, err)
		}
		for name, workflow := range r.Workflows {
			d, ok := c.workflows[workflow.Template]
			if !namePattern.MatchString(name) || !ok {
				return nil, fmt.Errorf("repository %s: invalid workflow %q or unknown template %q", id, name, workflow.Template)
			}
			for stepID := range workflow.Instructions {
				found := false
				for _, step := range d.Steps {
					if step.ID == stepID && step.Operation == agent.Operation {
						found = true
						break
					}
				}
				if !found {
					return nil, fmt.Errorf("repository %s workflow %s: instructions must reference an agent step, got %q", id, name, stepID)
				}
			}
		}
		r.ID = id
		c.repositories[id] = r
	}
	data, err := json.Marshal(struct {
		Factory   factoryConfig
		Workflows map[string]Definition
	}{f, c.workflows})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	c.digest = hex.EncodeToString(sum[:])
	return c, nil
}
