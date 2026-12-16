// Package config resolves named repositories and private remote-agent references.
package config

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"regexp"

	"gopkg.in/yaml.v3"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	repositoryURLScheme = "https"

	startingBranch          = "main"
	configLimit             = 1024 * 1024
	namespaceNameLimit      = 63
	agentNameLimit          = 253
	dnsLabelExpression      = `[a-z0-9]([-a-z0-9]*[a-z0-9])?`
	namespaceNameExpression = `^` + dnsLabelExpression + `$`
	agentNameExpression     = `^` + dnsLabelExpression + `(\.` + dnsLabelExpression + `)*$`
)

var (
	namespaceNamePattern = regexp.MustCompile(namespaceNameExpression)
	agentNamePattern     = regexp.MustCompile(agentNameExpression)
)

// AgentRef identifies a kagent Agent resource by its explicit namespace and name.
// Load requires a DNS label namespace and a DNS subdomain resource name.
// These provider references stay out of public work-item state.
type AgentRef struct {
	Namespace string `yaml:"namespace" json:"namespace"`
	Name      string `yaml:"name" json:"name"`
}

// SandboxTemplateRef selects the prepared sandbox template for a repository.
// It is frozen privately into a work item, not supplied by an expert.
type SandboxTemplateRef struct {
	Namespace string `yaml:"namespace" json:"namespace"`
	Template  string `yaml:"template" json:"template"`
}

// RepositoryConfig supplies a repository URL and optional sandbox template.
type RepositoryConfig struct {
	URL     string              `yaml:"url"`
	Sandbox *SandboxTemplateRef `yaml:"sandbox,omitempty"`
}

// Config binds logical repository and agent names to deployment resources.
// Foreman selects the operator-facing agent; Experts selects dedicated experts.
type Config struct {
	Foreman      AgentRef                    `yaml:"foreman"`
	Repositories map[string]RepositoryConfig `yaml:"repositories"`
	Experts      map[experts.Role]AgentRef   `yaml:"experts"`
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
	if !validAgent(cfg.Foreman) {
		return nil, fmt.Errorf("valid foreman binding is required")
	}
	if len(cfg.Repositories) == 0 {
		return nil, fmt.Errorf("repositories are required")
	}
	for _, role := range experts.Roles() {
		if !validAgent(cfg.Experts[role]) {
			return nil, fmt.Errorf("valid %s expert binding is required", role)
		}
	}
	for role, binding := range cfg.Experts {
		if binding == cfg.Foreman {
			return nil, fmt.Errorf("foreman and expert %s require distinct agent bindings", role)
		}
		if !experts.ValidRole(role) {
			return nil, fmt.Errorf("unknown expert role %q", role)
		}
		if role != experts.Platform && binding == cfg.Experts[experts.Platform] {
			return nil, fmt.Errorf("platform and %s expert require distinct agent bindings", role)
		}
	}
	for name, repo := range cfg.Repositories {
		if repo.Sandbox != nil && !validAgent(AgentRef{Namespace: repo.Sandbox.Namespace, Name: repo.Sandbox.Template}) {
			return nil, fmt.Errorf("invalid sandbox binding for repository %q", name)
		}
		u, err := url.Parse(repo.URL)
		if !workitems.ValidID(name) || err != nil || u.Scheme != repositoryURLScheme || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid repository %q", name)
		}
	}
	return &cfg, nil
}

func validAgent(a AgentRef) bool {
	return len(a.Namespace) <= namespaceNameLimit && namespaceNamePattern.MatchString(a.Namespace) &&
		len(a.Name) <= agentNameLimit && agentNamePattern.MatchString(a.Name)
}

// Resolve validates a creation input and freezes its configured repository binding.
// It returns an open work item without an ID; the application service allocates
// that identity. Invalid input and unknown repositories wrap workitems.ErrInvalid.
func (c *Config) Resolve(s workitems.Creation) (workitems.WorkItem, error) {
	if err := workitems.ValidateCreation(s); err != nil {
		return workitems.WorkItem{}, err
	}
	repo, ok := c.Repositories[s.Repository]
	if !ok {
		return workitems.WorkItem{}, fmt.Errorf("unknown repository %q: %w", s.Repository, workitems.ErrInvalid)
	}
	return workitems.WorkItem{Title: s.Title, Description: s.Description, Repository: workitems.Repository{Name: s.Repository, URL: repo.URL, BaseBranch: startingBranch}, Status: workitems.StatusOpen}, nil
}
