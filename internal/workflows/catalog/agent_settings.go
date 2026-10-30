package catalog

import (
	"fmt"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func (c *Catalog) resolveAgents(d definition.Definition) (map[string]*agentconfig.Runtime, error) {
	resolved := map[string]*agentconfig.Runtime{}
	for _, step := range d.Steps {
		descriptor, err := c.registry.Resolve(step.Operation, step.With)
		if err != nil {
			return nil, err
		}
		if !descriptor.Contract.AcceptsAgentSettings {
			if step.Agent != nil {
				return nil, fmt.Errorf("step %s does not accept agent settings", step.ID)
			}
			continue
		}
		w := c.workers[step.Worker]
		if w.Agent == nil {
			if step.Agent != nil {
				return nil, fmt.Errorf("step %s: worker has no agent defaults", step.ID)
			}
			continue
		}
		runtime, err := agentconfig.Resolve(*w.Agent, step.Agent, c.providers, c.servers)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", step.ID, err)
		}
		resolved[step.ID] = runtime
	}
	return resolved, nil
}
