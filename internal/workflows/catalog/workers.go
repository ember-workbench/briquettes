package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func validateWorkerCatalog(workers map[string]definition.WorkerDescriptor, registry *steps.Registry) error {
	queues := map[string]string{}
	for id, w := range workers {
		if !definition.ValidName(id) {
			return fmt.Errorf("invalid worker ID %q", id)
		}
		if strings.TrimSpace(w.Queue) == "" || strings.TrimSpace(w.Revision) == "" || len(w.Operations) == 0 {
			return fmt.Errorf("worker %s requires queue, revision and operations", id)
		}
		if w.WorkspaceOwner != "" && !steps.ValidID(w.WorkspaceOwner) {
			return fmt.Errorf("worker %s has invalid workspace owner", id)
		}
		if other, ok := queues[w.Queue]; ok {
			return fmt.Errorf("workers %s and %s share queue %q", other, id, w.Queue)
		}
		acceptsAgent := false
		for _, op := range w.Operations {
			workspaceRequired, agentSettings, ok := registry.Requirements(op)
			if !ok {
				return fmt.Errorf("worker %s has unknown operation %q", id, op)
			}
			if workspaceRequired && w.WorkspaceOwner == "" {
				return fmt.Errorf("worker %s requires a workspace owner for %s", id, op)
			}
			acceptsAgent = acceptsAgent || agentSettings
		}
		if w.Agent != nil && !acceptsAgent {
			return fmt.Errorf("worker %s does not support agent settings", id)
		}
		slices.Sort(w.Operations)
		w.Operations = slices.Compact(w.Operations)
		queues[w.Queue] = id
		workers[id] = w
	}
	if len(workers) == 0 {
		return fmt.Errorf("worker catalog is empty")
	}
	return nil
}
