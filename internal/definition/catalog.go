package definition

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"example.com/software-factory/internal/contracts"
)

type Catalog struct {
	workflows map[string]contracts.Definition
	workers   map[string]contracts.WorkerDescriptor
	personas  map[string]contracts.PersonaDescriptor
}

func Load(workflowDir, workerDir, personaDir string) (*Catalog, error) {
	c := &Catalog{workflows: map[string]contracts.Definition{}, workers: map[string]contracts.WorkerDescriptor{}, personas: map[string]contracts.PersonaDescriptor{}}
	for _, dir := range []string{workflowDir, workerDir, personaDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yaml") && !strings.HasSuffix(entry.Name(), ".yml")) {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("configuration symlink %s is unsupported", entry.Name())
			}
			data, err := readConfig(filepath.Join(dir, entry.Name()))
			if err != nil {
				return nil, err
			}
			switch dir {
			case workflowDir:
				d, err := Parse(data)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", entry.Name(), err)
				}
				if _, exists := c.workflows[d.Name]; exists {
					return nil, fmt.Errorf("duplicate workflow %q", d.Name)
				}
				c.workflows[d.Name] = d
			case workerDir:
				var w contracts.WorkerDescriptor
				if err := decode(data, &w); err != nil {
					return nil, err
				}
				if !namePattern.MatchString(w.ID) || w.Queue == "" || w.Revision == "" {
					return nil, fmt.Errorf("invalid worker descriptor")
				}
				if _, exists := c.workers[w.ID]; exists {
					return nil, fmt.Errorf("duplicate worker %q", w.ID)
				}
				c.workers[w.ID] = w
			case personaDir:
				var p contracts.PersonaDescriptor
				if err := decode(data, &p); err != nil {
					return nil, err
				}
				if !namePattern.MatchString(p.ID) || p.Revision == "" {
					return nil, fmt.Errorf("invalid persona descriptor")
				}
				if _, exists := c.personas[p.ID]; exists {
					return nil, fmt.Errorf("duplicate persona %q", p.ID)
				}
				if p.InstructionsFile != "" {
					if p.Instructions != "" {
						return nil, fmt.Errorf("persona %s: choose instructions or instructions_file", p.ID)
					}
					path := filepath.Join(personaDir, p.InstructionsFile)
					resolved, err := filepath.EvalSymlinks(path)
					if err != nil {
						return nil, err
					}
					root, err := filepath.Abs(personaDir)
					if err != nil {
						return nil, err
					}
					relative, err := filepath.Rel(root, resolved)
					absolute, absErr := filepath.Abs(path)
					if err != nil || absErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || resolved != absolute {
						return nil, fmt.Errorf("persona instruction path escapes root or uses symlink")
					}
					text, err := readConfig(path)
					if err != nil {
						return nil, err
					}
					if len(text) > MaxFileSize {
						return nil, fmt.Errorf("persona instructions too large")
					}
					p.Instructions = string(text)
					p.InstructionsFile = ""
				}
				if strings.TrimSpace(p.Instructions) == "" {
					return nil, fmt.Errorf("persona %s: empty instructions", p.ID)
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

func (c *Catalog) Workflow(name string) (contracts.Definition, bool) {
	d, ok := c.workflows[name]
	return d, ok
}
