package definition

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Catalog indexes validated definitions by declared identity, not filename.
// The API loads it at startup; accepted jobs receive a resolved copy.
type Catalog struct {
	workflows map[string]contracts.Definition
	workers   map[string]contracts.WorkerDescriptor
}

// Load reads the public catalog and validates cross-file references, capabilities,
// routes, and bindings. Invalid configuration prevents the API from accepting jobs.
func Load(workflowDir string) (*Catalog, error) {
	c := &Catalog{workflows: map[string]contracts.Definition{}, workers: map[string]contracts.WorkerDescriptor{}}
	entries, err := os.ReadDir(workflowDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml")) {
			continue
		}
		data, err := readWithin(workflowDir, entry.Name())
		if err != nil {
			return nil, err
		}
		d, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if _, exists := c.workflows[d.Name]; exists {
			return nil, fmt.Errorf("duplicate workflow %q", d.Name)
		}
		if err := c.validateDefinition(d); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", d.Name, err)
		}
		workers, _ := workflowWorkers(d)
		for id, w := range workers {
			if previous, exists := c.workers[id]; exists {
				if previous.Queue != w.Queue || previous.Revision != w.Revision || previous.WorkspaceOwner != w.WorkspaceOwner {
					return nil, fmt.Errorf("conflicting declarations for worker %q", id)
				}
				w.Operations = append(w.Operations, previous.Operations...)
				slices.Sort(w.Operations)
				w.Operations = slices.Compact(w.Operations)
			}
			for otherID, other := range c.workers {
				if otherID != id && other.Queue == w.Queue {
					return nil, fmt.Errorf("workers %s and %s share queue %q", id, otherID, w.Queue)
				}
			}
			c.workers[id] = w
		}
		c.workflows[d.Name] = d
	}
	if len(c.workflows) == 0 {
		return nil, fmt.Errorf("workflow catalog is empty")
	}
	return c, nil
}

// Worker returns routing and operations inferred from every use of this worker.
func (c *Catalog) Worker(id string) (contracts.WorkerDescriptor, bool) {
	w, ok := c.workers[id]
	w.Operations = slices.Clone(w.Operations)
	return w, ok
}

func workflowWorkers(d contracts.Definition) (map[string]contracts.WorkerDescriptor, error) {
	workers := map[string]contracts.WorkerDescriptor{}
	queues := map[string]string{}
	for id, declaration := range d.Workers {
		if !namePattern.MatchString(id) || strings.TrimSpace(declaration.Queue) == "" || strings.TrimSpace(declaration.Revision) == "" {
			return nil, fmt.Errorf("invalid worker declaration %q", id)
		}
		if declaration.WorkspaceOwner != "" && !contracts.ValidJobID(declaration.WorkspaceOwner) {
			return nil, fmt.Errorf("invalid workspace owner for worker %s", id)
		}
		if other, exists := queues[declaration.Queue]; exists {
			return nil, fmt.Errorf("workers %s and %s share queue %q", id, other, declaration.Queue)
		}
		queues[declaration.Queue] = id
		workers[id] = contracts.WorkerDescriptor{ID: id, Queue: declaration.Queue, Revision: declaration.Revision, WorkspaceOwner: declaration.WorkspaceOwner}
	}
	for _, step := range d.Steps {
		w, ok := workers[step.Worker]
		if !ok {
			return nil, fmt.Errorf("step %s references undeclared worker %q", step.ID, step.Worker)
		}
		switch step.Operation {
		case "git.checkout", "git.commit", "git.push", "patch.export", "agent.run":
			if !contracts.ValidJobID(w.WorkspaceOwner) {
				return nil, fmt.Errorf("worker %s requires a workspace owner for %s", w.ID, step.Operation)
			}
		}
		if !slices.Contains(w.Operations, step.Operation) {
			w.Operations = append(w.Operations, step.Operation)
		}
		workers[step.Worker] = w
	}
	for id, w := range workers {
		if len(w.Operations) == 0 {
			return nil, fmt.Errorf("unused worker %q", id)
		}
		slices.Sort(w.Operations)
		workers[id] = w
	}
	return workers, nil
}

// Mounted ConfigMaps commonly project files through ..data symlinks. Follow
// those within the supplied root, without accepting references outside it.
func readWithin(root, name string) ([]byte, error) {
	if filepath.IsAbs(name) {
		return nil, fmt.Errorf("configuration path must be relative to its root")
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	physical, err = filepath.Abs(physical)
	if err != nil {
		return nil, err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return nil, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(physical, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("configuration path escapes its root")
	}
	data, err := readConfig(target)
	if err == nil && len(data) > MaxFileSize {
		return nil, fmt.Errorf("configuration exceeds %d bytes", MaxFileSize)
	}
	return data, err
}

// Workflow looks up a declared workflow name. Call Resolve before submission to
// validate supplied inputs and freeze the selected configuration.
func (c *Catalog) Workflow(name string) (contracts.Definition, bool) {
	d, ok := c.workflows[name]
	return d, ok
}
