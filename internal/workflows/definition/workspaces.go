package definition

import (
	"fmt"
	"maps"
	"slices"

	"github.com/ember-workbench/briquettes/internal/agent/sessions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ResolveWorkspaces detaches routing before inheriting workers from declarations.
// Catalog capability validation remains separate from configuration resolution.
func ResolveWorkspaces(d Definition) (Definition, error) {
	d.Steps = slices.Clone(d.Steps)
	d.Workspaces = maps.Clone(d.Workspaces)
	for name, w := range d.Workspaces {
		if !ValidName(name) || !ValidName(w.Worker) {
			return d, fmt.Errorf("invalid workspace %q or worker %q", name, w.Worker)
		}
	}
	for i := range d.Steps {
		s := &d.Steps[i]
		if s.Workspace != "" {
			w, ok := d.Workspaces[s.Workspace]
			if !ok {
				return d, fmt.Errorf("step %s: unknown workspace %q", s.ID, s.Workspace)
			}
			if s.Worker != "" && s.Worker != w.Worker {
				return d, fmt.Errorf("step %s: worker conflicts with workspace %s", s.ID, s.Workspace)
			}
			s.Worker = w.Worker
		}
		if s.Conversation == "" && steps.IsAgentType(s.Type) {
			s.Conversation = sessions.Fresh
		}
		if s.Conversation != "" && s.Conversation != sessions.Fresh && s.Conversation != sessions.Resume {
			return d, fmt.Errorf("step %s: unknown conversation mode %q", s.ID, s.Conversation)
		}
	}
	return d, nil
}

func validateWorkspaces(d Definition, workers map[string]WorkerDescriptor) error {
	groups := map[string]string{}
	for name, ref := range d.Workspaces {
		worker, ok := workers[ref.Worker]
		if !ok || !steps.ValidID(worker.WorkspaceGroup) {
			return fmt.Errorf("workspace %s requires a worker with a workspace group", name)
		}
		if other, ok := groups[worker.WorkspaceGroup]; ok && other != ref.Worker {
			return fmt.Errorf("workers %s and %s cannot share workspace group %s", other, ref.Worker, worker.WorkspaceGroup)
		}
		groups[worker.WorkspaceGroup] = ref.Worker
	}
	return nil
}
