package definition

import (
	"encoding/json"
	"slices"
)

const (
	EnvFactoryConfig     = "FACTORY_CONFIG"
	DefaultFactoryConfig = "config/factory.yaml"
	EnvWorkflowDirectory = "WORKFLOW_DIR"
	DefaultWorkflowDir   = "config/workflows"
	CatalogSchemaVersion = 1
	YAMLExtension        = ".yaml"
	ShortYAMLExtension   = ".yml"
)

// RepositoryConfig supplies deployment-owned repository context and workflow availability.
type RepositoryConfig struct {
	ID         string   `json:"-"`
	URL        string   `json:"url"`
	BaseBranch string   `json:"base_branch"`
	Workflows  []string `json:"workflows"`
}

// Catalog is a startup snapshot. Lookups return copies so callers cannot change it.
type Catalog struct {
	repositories map[string]RepositoryConfig
	workflows    map[string]Definition
	workers      map[string]WorkerDescriptor
	digest       string
}

func (c *Catalog) Repository(id string) (RepositoryConfig, bool) {
	r, ok := c.repositories[id]
	r.Workflows = slices.Clone(r.Workflows)
	return r, ok
}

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

func (c *Catalog) Workflow(id string) (Definition, bool) {
	d, ok := c.workflows[id]
	if !ok {
		return Definition{}, false
	}
	// Definitions were validated and contain only JSON-compatible values.
	data, _ := json.Marshal(d)
	var copy Definition
	_ = json.Unmarshal(data, &copy)
	return copy, true
}

func (c *Catalog) Workers() map[string]WorkerDescriptor {
	result := make(map[string]WorkerDescriptor, len(c.workers))
	for id, w := range c.workers {
		w.Operations = slices.Clone(w.Operations)
		result[id] = w
	}
	return result
}
