package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBackendEffortAndDetachedProvider(t *testing.T) {
	for _, harness := range []string{"codex", "claude"} {
		for _, effort := range []string{"", "none", "minimal", "low", "medium", "high", "xhigh", "turbo"} {
			t.Run(harness+"/"+effort, func(t *testing.T) {
				providers := map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}
				runtime, err := Resolve(Worker{Harness: harness, Provider: "gateway", Model: "model"}, &Settings{ReasoningEffort: effort}, providers, nil)
				if effort == "turbo" || (harness == "claude" && (effort == "none" || effort == "minimal")) {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				require.Equal(t, effort, runtime.ReasoningEffort)
				providers["gateway"] = Provider{URL: "https://changed.example/v1", APIKeyEnv: "OTHER_KEY"}
				require.Equal(t, "https://gateway.example/v1", runtime.Provider.URL)
				require.Equal(t, "MODEL_KEY", runtime.Provider.APIKeyEnv)
				require.NoError(t, runtime.Validate())
				runtime.ReasoningEffort = "turbo"
				require.Error(t, runtime.Validate())
			})
		}
	}
}

func TestResolveOverridesAndToolOwnership(t *testing.T) {
	for _, harness := range []string{"codex", "claude"} {
		t.Run(harness, func(t *testing.T) {
			worker := Worker{Harness: harness, Provider: "gateway", Model: "default-model", ReasoningEffort: "medium", Tools: map[string][]string{"issues": {"ReadIssue"}}}
			providers := map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}
			servers := map[string]MCPServer{"issues": {URL: "https://tools.example/mcp", Tools: []string{"ReadIssue", "WriteIssue"}}}
			inherited, err := Resolve(worker, &Settings{Model: "override-model", ReasoningEffort: "high"}, providers, servers)
			require.NoError(t, err)
			require.Equal(t, "override-model", inherited.Model)
			require.Equal(t, "high", inherited.ReasoningEffort)
			require.Equal(t, []string{"ReadIssue"}, inherited.MCPServers["issues"].Tools)
			disabled, err := Resolve(worker, &Settings{Tools: map[string][]string{}}, providers, servers)
			require.NoError(t, err)
			require.Empty(t, disabled.MCPServers)
			override := &Settings{Tools: map[string][]string{"issues": {"WriteIssue"}}}
			selected, err := Resolve(worker, override, providers, servers)
			require.NoError(t, err)
			override.Tools["issues"][0] = "ReadIssue"
			server := servers["issues"]
			server.Tools[1] = "Changed"
			worker.Tools["issues"][0] = "Changed"
			require.Equal(t, []string{"WriteIssue"}, selected.MCPServers["issues"].Tools)
			require.Equal(t, []string{"ReadIssue"}, inherited.MCPServers["issues"].Tools)
			require.Equal(t, "default-model", worker.Model)
		})
	}
}
