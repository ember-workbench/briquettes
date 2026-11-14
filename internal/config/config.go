// Package config resolves named repositories and private remote-agent references.
package config

import (
	"bytes"
	"fmt"
	"io"
	"net/url"

	"github.com/ember-workbench/briquettes/internal/workitems"
	"gopkg.in/yaml.v3"
)

const (
	repositoryURLScheme = "https"

	startingBranch = "main"
	configLimit    = 1024 * 1024
)

// AgentRef identifies a kagent Agent resource by its explicit namespace and name.
// These provider references stay out of public work-item state.
type AgentRef struct {
	Namespace string `yaml:"namespace" json:"namespace"`
	Name      string `yaml:"name" json:"name"`
}

// RepositoryConfig supplies the HTTPS URL for a logical repository name.
type RepositoryConfig struct {
	URL string `yaml:"url"`
}

// Config binds logical repository and agent names to deployment resources.
// Agents is the set offered to the foreman; Foreman selects its own agent resource.
type Config struct {
	Repositories map[string]RepositoryConfig `yaml:"repositories"`
	Foreman      AgentRef                    `yaml:"foreman"`
	Agents       map[string]AgentRef         `yaml:"agents"`
}

// Load reads and validates one bounded YAML configuration document from r.
// Unknown fields, extra documents, invalid resource names, and unsupported
// repository URLs are rejected. The caller retains ownership of r.
func Load(r io.Reader) (*Config, error) {
	body, err := io.ReadAll(io.LimitReader(r, configLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	if len(body) > configLimit {
		return nil, fmt.Errorf("configuration exceeds size limit")
	}
	var cfg Config
	d := yaml.NewDecoder(bytes.NewReader(body))
	d.KnownFields(true)
	if err := d.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode configuration: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("configuration must contain one document")
	}
	if !validAgent(cfg.Foreman) || len(cfg.Agents) == 0 || len(cfg.Repositories) == 0 {
		return nil, fmt.Errorf("foreman, agents, and repositories are required")
	}
	for name, ref := range cfg.Agents {
		if !workitems.ValidID(name) || !validAgent(ref) {
			return nil, fmt.Errorf("invalid agent %q", name)
		}
	}
	for name, repo := range cfg.Repositories {
		u, err := url.Parse(repo.URL)
		if !workitems.ValidID(name) || err != nil || u.Scheme != repositoryURLScheme || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid repository %q", name)
		}
	}
	return &cfg, nil
}

func validAgent(a AgentRef) bool { return workitems.ValidID(a.Namespace) && workitems.ValidID(a.Name) }

// Resolve validates a submission and freezes its configured repository binding.
// It returns an open work item without an ID; the application service allocates
// that identity. Invalid input and unknown repositories wrap workitems.ErrInvalid.
func (c *Config) Resolve(s workitems.Submission) (workitems.WorkItem, error) {
	if err := workitems.ValidateSubmission(s); err != nil {
		return workitems.WorkItem{}, err
	}
	repo, ok := c.Repositories[s.Repository]
	if !ok {
		return workitems.WorkItem{}, fmt.Errorf("unknown repository %q: %w", s.Repository, workitems.ErrInvalid)
	}
	return workitems.WorkItem{Title: s.Title, Description: s.Description, Repository: workitems.Repository{Name: s.Repository, URL: repo.URL, BaseBranch: startingBranch}, Status: workitems.StatusOpen, Delegations: []workitems.Delegation{}}, nil
}
