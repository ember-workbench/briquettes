package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

// configuredBriquettes makes a request-local copy. Legacy native settings and
// model/provider flags cannot compete with a frozen runtime configuration.
func (briquettes *Briquettes) configuredBriquettes(runtime *agentconfig.Runtime) (*Briquettes, error) {
	if err := runtime.Validate(); err != nil {
		return nil, err
	}
	if briquettes.config.Backend != BackendMock && briquettes.config.Backend != runtime.Harness {
		return nil, fmt.Errorf("agent runtime harness %q does not match worker harness %q", runtime.Harness, briquettes.config.Backend)
	}
	local := *briquettes
	local.config = briquettes.config
	local.config.NativeConfigDir, local.config.Model, local.config.BaseURL = "", "", ""
	local.config.KeyVariable = runtime.Provider.APIKeyEnv
	local.config.APIKey = os.Getenv(runtime.Provider.APIKeyEnv)
	if runtime.Harness == BackendClaude {
		local.config.Model = runtime.Model
		local.config.BaseURL = runtime.Provider.URL
		local.config.KeyVariable = EnvClaudeAuthToken
		local.config.runtimeConfigured = true
	}
	local.config.PassEnv = slices.Clone(briquettes.config.PassEnv)
	if local.config.Backend != BackendMock && local.config.APIKey == "" {
		return nil, fmt.Errorf("missing model credential %s", runtime.Provider.APIKeyEnv)
	}
	for _, server := range runtime.MCPServers {
		if server.BearerTokenEnv != "" {
			if local.config.Backend != BackendMock && os.Getenv(server.BearerTokenEnv) == "" {
				return nil, fmt.Errorf("missing MCP credential %s", server.BearerTokenEnv)
			}
			local.config.PassEnv = append(local.config.PassEnv, server.BearerTokenEnv)
		}
	}
	return &local, nil
}

// writeRuntimeConfig is the native harness translation boundary. The trusted
// session is outside the checkout; tool isolation can later be implemented by
// the execution layer without moving configuration into the workspace.
func writeRuntimeConfig(dir string, runtime *agentconfig.Runtime) error {
	if runtime.Harness == BackendClaude {
		return writeClaudeConfig(dir, runtime)
	}
	var b strings.Builder
	field := func(name string, value any) {
		// JSON strings/arrays are valid TOML basic strings/arrays. Unlike Go quoting,
		// JSON never emits TOML-incompatible \x escapes for control characters.
		encoded, _ := json.Marshal(value)
		fmt.Fprintf(&b, "%s = %s\n", name, encoded)
	}
	field("model", runtime.Model)
	if runtime.ReasoningEffort != "" {
		field("model_reasoning_effort", runtime.ReasoningEffort)
	}
	field("model_provider", codexProviderID)
	field("web_search", "disabled")
	policy := runtime.Codex.WithDefaults()
	fmt.Fprintln(&b, "\n[features]")
	field(codexMultiAgentFeature, *policy.MultiAgent)
	fmt.Fprintf(&b, "\n[model_providers.%s]\n", codexProviderID)
	field("name", "Factory provider")
	field("base_url", strings.TrimRight(runtime.Provider.URL, "/"))
	field("wire_api", "responses")
	field("env_key", runtime.Provider.APIKeyEnv)
	field("requires_openai_auth", false)
	field("supports_websockets", false)
	names := make([]string, 0, len(runtime.MCPServers))
	for name := range runtime.MCPServers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		server := runtime.MCPServers[name]
		quoted, _ := json.Marshal(name)
		fmt.Fprintf(&b, "\n[mcp_servers.%s]\n", quoted)
		field("url", server.URL)
		field("enabled_tools", server.Tools)
		if server.BearerTokenEnv != "" {
			field("bearer_token_env_var", server.BearerTokenEnv)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, codexConfigFile), []byte(b.String()), 0600); err != nil {
		return fmt.Errorf("write Codex invocation configuration: %w", err)
	}
	return nil
}
