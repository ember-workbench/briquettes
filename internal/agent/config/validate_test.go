package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentialReferencesProtectServiceAndProcessEnvironment(t *testing.T) {
	for _, name := range []string{"API_TOKEN", "API_SERVICE_TOKEN", "HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "PATH", "LD_PRELOAD", "NODE_OPTIONS", "bad-name", ""} {
		require.Error(t, ValidateCredentialEnv(name), name)
	}
	for _, name := range []string{"MODEL_KEY", "ANTHROPIC_AUTH_TOKEN", "TOOLS_TOKEN"} {
		require.NoError(t, ValidateCredentialEnv(name), name)
	}
}

func TestResolveRejectsUnknownSelections(t *testing.T) {
	agent := Agent{Harness: "standard", Provider: "gateway", Model: "model"}
	harness := Harness{Type: "codex", Tools: map[string][]string{"issues": {"ReadIssue"}}}
	providers := map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}
	servers := map[string]MCPServer{"issues": {URL: "https://tools.example/mcp", Tools: []string{"ReadIssue"}}}
	for _, tc := range []struct {
		name     string
		change   func(*Agent, *Harness)
		override *Settings
	}{
		{name: "unknown harness", change: func(_ *Agent, h *Harness) { h.Type = "unknown" }},
		{name: "unknown provider", change: func(a *Agent, _ *Harness) { a.Provider = "missing" }},
		{name: "unknown default server", change: func(_ *Agent, h *Harness) { h.Tools = map[string][]string{"missing": {"ReadIssue"}} }},
		{name: "unknown default tool", change: func(_ *Agent, h *Harness) { h.Tools = map[string][]string{"issues": {"DeleteIssue"}} }},
		{name: "unknown override tool", override: &Settings{Tools: map[string][]string{"issues": {"DeleteIssue"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := agent
			h := harness
			if tc.change != nil {
				tc.change(&copy, &h)
			}
			_, err := Resolve(copy, h, tc.override, providers, servers)
			require.Error(t, err)
		})
	}
}
