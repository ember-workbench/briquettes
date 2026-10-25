package definition

import (
	"fmt"
	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/agentconfig"
)

func (c *Catalog) resolveAgents(d Definition) (map[string]*agentconfig.Runtime, error) {
	resolved := map[string]*agentconfig.Runtime{}
	for _, step := range d.Steps {
		if step.Operation != agent.Operation {
			if step.Agent != nil {
				return nil, fmt.Errorf("step %s: agent settings require agent.run", step.ID)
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
