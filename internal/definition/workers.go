package definition

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
)

// DefaultWorkerDir locates the image-bundled deployment worker descriptors.
const DefaultWorkerDir = "config/workers"

// EnvWorkerDirectory selects the deployment-owned worker catalog.
const EnvWorkerDirectory = "WORKER_DIR"

// LoadWorkers reads deployment-owned capabilities independently of workflows.
func LoadWorkers(dir string) (map[string]WorkerDescriptor, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	workers := map[string]WorkerDescriptor{}
	queues := map[string]string{}
	for _, entry := range entries {
		ext := filepath.Ext(entry.Name())
		if entry.IsDir() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ext)
		if !namePattern.MatchString(id) {
			return nil, fmt.Errorf("invalid worker ID %q", id)
		}
		if _, ok := workers[id]; ok {
			return nil, fmt.Errorf("duplicate worker %q", id)
		}
		data, err := readWithin(dir, entry.Name())
		if err != nil {
			return nil, err
		}
		// ID is supplied by the filename, never authored in the descriptor body.
		var config struct {
			Queue          string   `json:"queue"`
			Revision       string   `json:"revision"`
			WorkspaceOwner string   `json:"workspace_owner,omitempty"`
			Operations     []string `json:"operations"`
		}
		if err := decode(data, &config); err != nil {
			return nil, fmt.Errorf("worker %s: %w", id, err)
		}
		w := WorkerDescriptor{ID: id, Queue: config.Queue, Revision: config.Revision, WorkspaceOwner: config.WorkspaceOwner, Operations: config.Operations}
		if strings.TrimSpace(w.Queue) == "" || strings.TrimSpace(w.Revision) == "" || len(w.Operations) == 0 {
			return nil, fmt.Errorf("worker %s requires queue, revision and operations", id)
		}
		if w.WorkspaceOwner != "" && !execution.ValidID(w.WorkspaceOwner) {
			return nil, fmt.Errorf("worker %s has invalid workspace owner", id)
		}
		if other, ok := queues[w.Queue]; ok {
			return nil, fmt.Errorf("workers %s and %s share queue %q", other, id, w.Queue)
		}
		for _, op := range w.Operations {
			switch op {
			case agent.Operation:
				if w.WorkspaceOwner == "" {
					return nil, fmt.Errorf("worker %s requires a workspace owner for %s", id, op)
				}
			case githubpr.Operation, githubci.Operation:
			default:
				return nil, fmt.Errorf("worker %s has unknown operation %q", id, op)
			}
		}
		slices.Sort(w.Operations)
		w.Operations = slices.Compact(w.Operations)
		queues[w.Queue] = id
		workers[id] = w
	}
	if len(workers) == 0 {
		return nil, fmt.Errorf("worker catalog is empty")
	}
	return workers, nil
}
