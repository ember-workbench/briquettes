package definition

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
)

func validateWorkerCatalog(workers map[string]WorkerDescriptor) error {
	queues := map[string]string{}
	for id, w := range workers {
		if !namePattern.MatchString(id) {
			return fmt.Errorf("invalid worker ID %q", id)
		}
		if strings.TrimSpace(w.Queue) == "" || strings.TrimSpace(w.Revision) == "" || len(w.Operations) == 0 {
			return fmt.Errorf("worker %s requires queue, revision and operations", id)
		}
		if w.WorkspaceOwner != "" && !execution.ValidID(w.WorkspaceOwner) {
			return fmt.Errorf("worker %s has invalid workspace owner", id)
		}
		if other, ok := queues[w.Queue]; ok {
			return fmt.Errorf("workers %s and %s share queue %q", other, id, w.Queue)
		}
		for _, op := range w.Operations {
			switch op {
			case agent.Operation:
				if w.WorkspaceOwner == "" {
					return fmt.Errorf("worker %s requires a workspace owner for %s", id, op)
				}
			case githubpr.Operation, githubci.Operation:
			default:
				return fmt.Errorf("worker %s has unknown operation %q", id, op)
			}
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
