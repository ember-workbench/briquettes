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
	worker := Worker{Harness: "codex", Provider: "gateway", Model: "model", Tools: map[string][]string{"issues": {"ReadIssue"}}}
	providers := map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}
	servers := map[string]MCPServer{"issues": {URL: "https://tools.example/mcp", Tools: []string{"ReadIssue"}}}
	for _, tc := range []struct {
		name     string
		change   func(*Worker)
		override *Settings
	}{
		{name: "unknown harness", change: func(w *Worker) { w.Harness = "unknown" }},
		{name: "unknown provider", change: func(w *Worker) { w.Provider = "missing" }},
		{name: "unknown default server", change: func(w *Worker) { w.Tools = map[string][]string{"missing": {"ReadIssue"}} }},
		{name: "unknown default tool", change: func(w *Worker) { w.Tools = map[string][]string{"issues": {"DeleteIssue"}} }},
		{name: "unknown override tool", override: &Settings{Tools: map[string][]string{"issues": {"DeleteIssue"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := worker
			if tc.change != nil {
				tc.change(&copy)
			}
			_, err := Resolve(copy, tc.override, providers, servers)
			require.Error(t, err)
		})
	}
}
