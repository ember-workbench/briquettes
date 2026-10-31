package catalog

import (
	"fmt"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func (c *Catalog) resolveAgents(d definition.Definition) (map[string]*agentconfig.Runtime, error) {
	resolved := map[string]*agentconfig.Runtime{}
	for _, step := range d.Steps {
		descriptor, err := c.registry.Resolve(step.Type)
		if err != nil {
			return nil, err
		}
		if !descriptor.Contract.AcceptsAgentSettings {
			if step.Agent != "" || step.AgentOverrides != nil {
				return nil, fmt.Errorf("step %s does not accept agent settings", step.ID)
			}
			continue
		}
		agent, ok := c.agents[step.Agent]
		if !ok {
			return nil, fmt.Errorf("step %s: unknown agent %q", step.ID, step.Agent)
		}
		harness, ok := c.harnesses[agent.Harness]
		if !ok {
			return nil, fmt.Errorf("step %s: unknown harness %q", step.ID, agent.Harness)
		}
		runtime, err := agentconfig.Resolve(agent, harness, step.AgentOverrides, c.providers, c.servers)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", step.ID, err)
		}
		resolved[step.ID] = runtime
	}
	return resolved, nil
}
