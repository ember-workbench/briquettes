package config

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
)

const maxSettingLength = 256

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidateName checks a configured agent/provider/tool identifier.
func ValidateName(name string) error {
	if len(name) == 0 || len(name) > maxSettingLength || !identifier.MatchString(name) {
		return fmt.Errorf("invalid configuration name %q", name)
	}
	return nil
}

func validateURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("expected HTTP(S) URL without credentials, query or fragment")
	}
	return nil
}

// ValidateCredentialEnv excludes service credentials and process configuration.
func ValidateCredentialEnv(name string) error {
	if !environmentName.MatchString(name) {
		return fmt.Errorf("invalid credential environment reference %q", name)
	}
	switch name {
	case apiauth.EnvToken, apiauth.EnvServiceToken, "HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "NODE_OPTIONS", "BASH_ENV", "ENV":
		return fmt.Errorf("reserved credential environment reference %q", name)
	}
	return nil
}

// Validate checks the configuration's required identifiers and supported settings.
func (p Provider) Validate() error {
	if err := validateURL(p.URL); err != nil {
		return fmt.Errorf("model provider: %w", err)
	}
	return ValidateCredentialEnv(p.APIKeyEnv)
}

// Validate checks the configuration's required identifiers and supported settings.
func (s MCPServer) Validate() error {
	if err := validateURL(s.URL); err != nil {
		return fmt.Errorf("MCP server: %w", err)
	}
	if s.BearerTokenEnv != "" {
		if err := ValidateCredentialEnv(s.BearerTokenEnv); err != nil {
			return err
		}
	}
	return validateToolList(s.Tools)
}

func validateToolList(tools []string) error {
	seen := map[string]bool{}
	if len(tools) == 0 {
		return fmt.Errorf("MCP server selection must name at least one tool")
	}
	for _, tool := range tools {
		if strings.TrimSpace(tool) == "" || len(tool) > maxSettingLength || strings.ContainsFunc(tool, unicode.IsControl) || seen[tool] {
			return fmt.Errorf("invalid or duplicate MCP tool")
		}
		seen[tool] = true
	}
	return nil
}

// Validate checks the configuration's required identifiers and supported settings.
func (s Settings) Validate() error {
	if s.Model != "" && (strings.TrimSpace(s.Model) != s.Model || len(s.Model) > maxSettingLength || strings.ContainsFunc(s.Model, unicode.IsControl)) {
		return fmt.Errorf("invalid model")
	}
	switch s.ReasoningEffort {
	case "", EffortNone, EffortMinimal, EffortLow, EffortMedium, EffortHigh, EffortXHigh:
	default:
		return fmt.Errorf("unsupported reasoning effort %q", s.ReasoningEffort)
	}
	for name, tools := range s.Tools {
		if err := ValidateName(name); err != nil {
			return err
		}
		if err := validateToolList(tools); err != nil {
			return err
		}
	}
	return nil
}

// Resolve validates defaults and overrides against the
// catalog, returning detached selected connection definitions.
func Resolve(w Worker, override *Settings, providers map[string]Provider, servers map[string]MCPServer) (*Runtime, error) {
	if w.Harness != HarnessCodex && w.Harness != HarnessClaude && w.Harness != HarnessMock {
		return nil, fmt.Errorf("configured agent settings unsupported by harness %q", w.Harness)
	}
	if err := validateExecution(w.Harness, w.Claude, w.Codex); err != nil {
		return nil, err
	}
	if err := w.Settings.Validate(); err != nil {
		return nil, err
	}
	if w.Model == "" {
		return nil, fmt.Errorf("worker agent requires a model")
	}
	provider, ok := providers[w.Provider]
	if !ok {
		return nil, fmt.Errorf("unknown model provider %q", w.Provider)
	}
	if err := provider.Validate(); err != nil {
		return nil, err
	}
	if err := validateSelection(w.Tools, servers); err != nil {
		return nil, err
	}
	selected := w.Settings
	if override != nil {
		if err := override.Validate(); err != nil {
			return nil, err
		}
		if override.Model != "" {
			selected.Model = override.Model
		}
		if override.ReasoningEffort != "" {
			selected.ReasoningEffort = override.ReasoningEffort
		}
		if override.Tools != nil {
			selected.Tools = override.Tools
		}
	}
	if err := validateSelection(selected.Tools, servers); err != nil {
		return nil, err
	}
	r := &Runtime{Harness: w.Harness, Model: selected.Model, ReasoningEffort: selected.ReasoningEffort, Provider: provider, MCPServers: map[string]MCPServer{}}
	if w.Harness == HarnessClaude {
		policy := w.Claude.WithDefaults()
		r.Claude = &policy
	}
	if w.Harness == HarnessCodex {
		policy := w.Codex.WithDefaults()
		r.Codex = &policy
	}
	for name, tools := range selected.Tools {
		server := servers[name]
		server.Tools = slices.Clone(tools)
		r.MCPServers[name] = server
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}

func validateSelection(selected map[string][]string, servers map[string]MCPServer) error {
	for name, tools := range selected {
		server, ok := servers[name]
		if !ok {
			return fmt.Errorf("unknown MCP server %q", name)
		}
		if err := validateToolList(tools); err != nil {
			return err
		}
		for _, tool := range tools {
			if !slices.Contains(server.Tools, tool) {
				return fmt.Errorf("unknown MCP tool %s.%s", name, tool)
			}
		}
	}
	return nil
}

// Validate rechecks activity inputs before a native process can consume them.
func (r Runtime) Validate() error {
	if r.Harness != HarnessCodex && r.Harness != HarnessClaude && r.Harness != HarnessMock {
		return fmt.Errorf("configured agent settings unsupported by harness %q", r.Harness)
	}
	if err := validateExecution(r.Harness, r.Claude, r.Codex); err != nil {
		return err
	}
	if r.Harness == HarnessClaude {
		switch r.ReasoningEffort {
		case "", EffortLow, EffortMedium, EffortHigh, EffortXHigh:
		default:
			return fmt.Errorf("unsupported Claude reasoning effort %q", r.ReasoningEffort)
		}
	}
	if r.Model == "" {
		return fmt.Errorf("agent runtime requires a model")
	}
	if err := (Settings{Model: r.Model, ReasoningEffort: r.ReasoningEffort}).Validate(); err != nil {
		return err
	}
	if err := r.Provider.Validate(); err != nil {
		return err
	}
	for name, server := range r.MCPServers {
		if err := ValidateName(name); err != nil {
			return err
		}
		if err := server.Validate(); err != nil {
			return err
		}
	}
	return nil
}
