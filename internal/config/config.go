// Package config resolves named repositories and private remote-agent references.
package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	repositoryURLScheme = "https"
	// DefaultNamespace is the deployment namespace used outside Kubernetes.
	DefaultNamespace = "briquettes"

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

// RepositoryConfig supplies a repository URL and optional sandbox template.
type RepositoryConfig struct {
	URL     string `yaml:"url"`
	Sandbox string `yaml:"sandbox,omitempty"`
	Team    string `yaml:"team"`
}

// Config defines deployment repositories and their assigned teams.
type Config struct {
	Teams        map[string]Team             `yaml:"teams"`
	Repositories map[string]RepositoryConfig `yaml:"repositories"`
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
	if len(cfg.Repositories) == 0 {
		return nil, fmt.Errorf("repositories are required")
	}
	for id, team := range cfg.Teams {
		if !teamKeyPattern.MatchString(id) {
			return nil, fmt.Errorf("invalid team ID %q", id)
		}
		if err := validateTeam(team); err != nil {
			return nil, fmt.Errorf("team %q: %w", id, err)
		}
	}
	for name, repo := range cfg.Repositories {
		if _, ok := cfg.Teams[repo.Team]; !ok {
			return nil, fmt.Errorf("repository %q requires a configured team", name)
		}
		if repo.Sandbox != "" && !validResourceName(repo.Sandbox) {
			return nil, fmt.Errorf("invalid sandbox binding for repository %q", name)
		}
		u, err := url.Parse(repo.URL)
		if !ValidRepositoryName(name) || err != nil || u.Scheme != repositoryURLScheme || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid repository %q", name)
		}
	}
	return &cfg, nil
}

func validateTeam(team Team) error {
	if strings.TrimSpace(team.Name) == "" || !validResourceName(team.Foreman) {
		return fmt.Errorf("team name and valid foreman are required")
	}
	for id, expert := range team.Experts {
		if id == team.Foreman {
			return fmt.Errorf("foreman %q cannot also be a delegate", id)
		}
		if !validResourceName(id) || strings.TrimSpace(expert.Description) == "" {
			return fmt.Errorf("invalid expert name or description for %q", id)
		}
	}
	return nil
}

// RepositoryTeam selects the named team assigned to a configured repository.
func (c *Config) RepositoryTeam(repository string) (Team, bool) {
	team, ok := c.Teams[c.Repositories[repository].Team]
	return team, ok
}

// ValidNamespace reports whether the deployment namespace is a Kubernetes DNS label.
func ValidNamespace(namespace string) bool {
	return len(namespace) <= namespaceNameLimit && namespaceNamePattern.MatchString(namespace)
}

func validResourceName(name string) bool {
	return len(name) <= agentNameLimit && agentNamePattern.MatchString(name)
}

// RepositoryOption identifies a configured repository selectable for work.
type RepositoryOption struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ListRepositories returns names and URLs from the same loaded configuration
// used for creation, sorted by name. It returns a non-nil slice of independent
// values and performs no external I/O or work-item lookup.
func (c *Config) ListRepositories() []RepositoryOption {
	result := make([]RepositoryOption, 0, len(c.Repositories))
	for name, repository := range c.Repositories {
		result = append(result, RepositoryOption{Name: name, URL: repository.URL})
	}
	slices.SortFunc(result, func(a, b RepositoryOption) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result
}

const (
	httpsScheme      = "https"
	defaultHTTPSPort = 443
)

// HTTPSOrigin returns a canonical HTTPS origin with a lowercase host and no default port.
// It accepts an optional root path and rejects paths, credentials, queries and fragments.
func HTTPSOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != httpsScheme || u.Hostname() == "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") || (u.Path != "" && u.Path != "/") {
		return "", errors.New("expected an HTTPS origin")
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		address, err := netip.ParseAddr(host)
		if err != nil || !address.Is6() || address.Zone() != "" {
			return "", errors.New("invalid IPv6 host")
		}
		host = address.String()
	}
	port := uint64(defaultHTTPSPort)
	if value := u.Port(); value != "" {
		port, err = strconv.ParseUint(value, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("invalid HTTPS origin port")
		}
	}
	if port != defaultHTTPSPort {
		host = net.JoinHostPort(host, strconv.FormatUint(port, 10))
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return httpsScheme + "://" + host, nil
}

var teamKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
var repositoryNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ValidRepositoryName checks the configured repository key syntax.
func ValidRepositoryName(name string) bool { return repositoryNamePattern.MatchString(name) }
