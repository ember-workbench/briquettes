package agentconfig

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestClaudeFrozenSettingsAndEffort(t *testing.T) {
	providers := map[string]Provider{"claude": {URL: "https://service-01.example.invalid/llm/ollama", APIKeyEnv: "ANTHROPIC_AUTH_TOKEN"}}
	for _, effort := range []string{"", "low", "medium", "high", "xhigh", "none", "minimal"} {
		t.Run(effort, func(t *testing.T) {
			w := Worker{Harness: "claude", Provider: "claude", Settings: Settings{Model: "glm-5.3"}}
			r, err := Resolve(w, &Settings{ReasoningEffort: effort}, providers, nil)
			if effort == "none" || effort == "minimal" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.NoError(t, r.Validate())
			require.Equal(t, effort, r.ReasoningEffort)
			providers["claude"] = Provider{URL: "https://changed.example", APIKeyEnv: "OTHER"}
			require.Equal(t, "https://service-01.example.invalid/llm/ollama", r.Provider.URL)
			providers["claude"] = Provider{URL: "https://service-01.example.invalid/llm/ollama", APIKeyEnv: "ANTHROPIC_AUTH_TOKEN"}
			r.ReasoningEffort = "minimal"
			require.Error(t, r.Validate())
		})
	}
}
