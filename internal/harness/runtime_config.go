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

// configuredBriquettes resolves request-local credentials without mutating shared
// process wiring or the frozen runtime.
func (briquettes *Briquettes) configuredBriquettes(runtime *agentconfig.Runtime) (*Briquettes, error) {
	if err := runtime.Validate(); err != nil {
		return nil, err
	}
	local := *briquettes
	local.runtime = runtime
	if local.backend != BackendMock {
		local.backend = runtime.Harness
	}
	if local.backend == BackendMock && local.config.MockResponse == nil {
		return nil, fmt.Errorf("mock responder is not configured")
	}
	local.apiKey = os.Getenv(runtime.Provider.APIKeyEnv)
	local.config.PassEnv = slices.Clone(briquettes.config.PassEnv)
	if local.backend != BackendMock && local.apiKey == "" {
		return nil, fmt.Errorf("missing model credential %s", runtime.Provider.APIKeyEnv)
	}
	for _, server := range runtime.MCPServers {
		if server.BearerTokenEnv != "" {
			if local.backend != BackendMock && os.Getenv(server.BearerTokenEnv) == "" {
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
