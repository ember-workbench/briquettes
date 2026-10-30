package catalog

import (
	"encoding/json"
	"maps"
	"slices"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	// EnvFactoryConfig names the factory configuration file environment setting.
	EnvFactoryConfig = "FACTORY_CONFIG"
	// DefaultFactoryConfig selects the factory configuration file when no path is supplied.
	DefaultFactoryConfig = "config/factory.yaml"
	// EnvWorkflowTemplateDirectory names the workflow template directory environment setting.
	EnvWorkflowTemplateDirectory = "WORKFLOW_TEMPLATE_DIR"
	// DefaultWorkflowTemplateDir selects the template directory when no path is supplied.
	DefaultWorkflowTemplateDir = "config/workflow-templates"
	// CatalogSchemaVersion identifies the supported factory configuration format.
	CatalogSchemaVersion = 1
	// YAMLExtension is the long workflow-template filename suffix.
	YAMLExtension = ".yaml"
	// ShortYAMLExtension is the short workflow-template filename suffix.
	ShortYAMLExtension = ".yml"
)

// RepositoryConfig supplies deployment-owned repository context and workflow availability.
type RepositoryConfig struct {
	ID         string                        `json:"-"`
	URL        string                        `json:"url"`
	BaseBranch string                        `json:"base_branch"`
	Workflows  map[string]RepositoryWorkflow `json:"workflows"`
}

// RepositoryWorkflow names one use of a template with optional instruction replacements.
type RepositoryWorkflow struct {
	Template     string            `json:"template"`
	Instructions map[string]string `json:"instructions,omitempty"`
}

// Catalog is a startup snapshot. Lookups return copies so callers cannot change it.
type Catalog struct {
	providers    map[string]agentconfig.Provider
	servers      map[string]agentconfig.MCPServer
	repositories map[string]RepositoryConfig
	workflows    map[string]definition.Definition
	workers      map[string]definition.WorkerDescriptor
	registry     *steps.Registry
	digest       string
}

// Repository returns detached configuration and whether the repository ID exists.
func (c *Catalog) Repository(id string) (RepositoryConfig, bool) {
	r, ok := c.repositories[id]
	r.Workflows = maps.Clone(r.Workflows)
	for id, w := range r.Workflows {
		w.Instructions = maps.Clone(w.Instructions)
		r.Workflows[id] = w
	}
	return r, ok
}

// Repositories returns detached configured repositories in stable ID order.
func (c *Catalog) Repositories() []RepositoryConfig {
	ids := make([]string, 0, len(c.repositories))
	for id := range c.repositories {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	result := make([]RepositoryConfig, 0, len(ids))
	for _, id := range ids {
		r, _ := c.Repository(id)
		result = append(result, r)
	}
	return result
}

// Template returns a detached workflow template by ID.
func (c *Catalog) Template(id string) (definition.Definition, bool) {
	d, ok := c.workflows[id]
	if !ok {
		return definition.Definition{}, false
	}
	// Definitions were validated and contain only JSON-compatible values.
	data, _ := json.Marshal(d)
	var copy definition.Definition
	_ = json.Unmarshal(data, &copy)
	return copy, true
}

// Workers returns detached advertised worker metadata.
func (c *Catalog) Workers() map[string]definition.WorkerDescriptor {
	result := make(map[string]definition.WorkerDescriptor, len(c.workers))
	for id, w := range c.workers {
		w.Operations = slices.Clone(w.Operations)
		if w.Agent != nil {
			data, _ := json.Marshal(w.Agent)
			var copy agentconfig.Worker
			_ = json.Unmarshal(data, &copy)
			w.Agent = &copy
		}
		result[id] = w
	}
	return result
}
