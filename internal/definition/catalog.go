package definition

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Catalog indexes validated definitions by declared identity, not filename.
// The API loads it at startup; accepted jobs receive a resolved copy.
type Catalog struct {
	workflows map[string]contracts.Definition
	workers   map[string]contracts.WorkerDescriptor
	personas  map[string]contracts.PersonaDescriptor
}

// Load reads the public catalog and validates cross-file references, capabilities,
// routes, and bindings. Invalid configuration prevents the API from accepting jobs.
func Load(workflowDir, workerDir, personaDir string) (*Catalog, error) {
	c := &Catalog{workflows: map[string]contracts.Definition{}, workers: map[string]contracts.WorkerDescriptor{}, personas: map[string]contracts.PersonaDescriptor{}}
	for kind, dir := range []string{workflowDir, workerDir, personaDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml")) {
				continue
			}
			data, err := readWithin(dir, entry.Name())
			if err != nil {
				return nil, err
			}
			switch kind {
			case 0:
				d, err := Parse(data)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", entry.Name(), err)
				}
				if _, exists := c.workflows[d.Name]; exists {
					return nil, fmt.Errorf("duplicate workflow %q", d.Name)
				}
				c.workflows[d.Name] = d
			case 1:
				w, err := parseWorker(data)
				if err != nil {
					return nil, err
				}
				if _, exists := c.workers[w.ID]; exists {
					return nil, fmt.Errorf("duplicate worker %q", w.ID)
				}
				c.workers[w.ID] = w
			case 2:
				p, err := parsePersona(dir, data)
				if err != nil {
					return nil, err
				}
				if _, exists := c.personas[p.ID]; exists {
					return nil, fmt.Errorf("duplicate persona %q", p.ID)
				}
				c.personas[p.ID] = p
			}
		}
	}
	for _, d := range c.workflows {
		if err := c.validateDefinition(d); err != nil {
			return nil, fmt.Errorf("workflow %s: %w", d.Name, err)
		}
	}
	return c, nil
}

// LoadWorker reads one worker’s advertised capabilities without loading a model
// harness or the rest of the API catalog.
func LoadWorker(file string) (contracts.WorkerDescriptor, error) {
	data, err := readWithin(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return contracts.WorkerDescriptor{}, err
	}
	return parseWorker(data)
}

// LoadPersona resolves instructions relative to the descriptor directory, including
// contained ConfigMap projection symlinks, and checks the supported result contracts.
func LoadPersona(file string) (contracts.PersonaDescriptor, error) {
	data, err := readWithin(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return contracts.PersonaDescriptor{}, err
	}
	return parsePersona(filepath.Dir(file), data)
}

func parseWorker(data []byte) (contracts.WorkerDescriptor, error) {
	var w contracts.WorkerDescriptor
	if err := decode(data, &w); err != nil {
		return w, err
	}
	if !namePattern.MatchString(w.ID) || w.Queue == "" || w.Revision == "" || len(w.Operations) == 0 {
		return w, fmt.Errorf("invalid worker descriptor")
	}
	if err := uniqueNames(w.Operations); err != nil {
		return w, fmt.Errorf("worker operations: %w", err)
	}
	if err := uniqueNames(w.Personas); err != nil {
		return w, fmt.Errorf("worker personas: %w", err)
	}
	return w, nil
}

func parsePersona(dir string, data []byte) (contracts.PersonaDescriptor, error) {
	var p contracts.PersonaDescriptor
	if err := decode(data, &p); err != nil {
		return p, err
	}
	if !namePattern.MatchString(p.ID) || p.Revision == "" || len(p.ResultContracts) == 0 {
		return p, fmt.Errorf("invalid persona descriptor")
	}
	if err := uniqueNames(p.ResultContracts); err != nil {
		return p, fmt.Errorf("persona result contracts: %w", err)
	}
	for _, contract := range p.ResultContracts {
		switch contract {
		case "implementation", "review", "report":
		default:
			return p, fmt.Errorf("unsupported persona result contract %s", contract)
		}
	}
	if p.InstructionsFile != "" {
		if p.Instructions != "" {
			return p, fmt.Errorf("persona %s: choose instructions or instructions_file", p.ID)
		}
		text, err := readWithin(dir, p.InstructionsFile)
		if err != nil {
			return p, err
		}
		p.Instructions = string(text)
		p.InstructionsFile = ""
	}
	if strings.TrimSpace(p.Instructions) == "" {
		return p, fmt.Errorf("persona %s: empty instructions", p.ID)
	}
	return p, nil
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

func uniqueNames(values []string) error {
	seen := map[string]bool{}
	for _, value := range values {
		if strings.TrimSpace(value) == "" || seen[value] {
			return fmt.Errorf("blank or duplicate entry %q", value)
		}
		seen[value] = true
	}
	return nil
}
