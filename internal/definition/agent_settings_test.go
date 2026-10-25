package definition

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func configuredCatalog(t *testing.T) string {
	t.Helper()
	text := catalogFixture(t)
	text = strings.Replace(text, "  coder:\n", `  coder:
    agent:
      harness: codex
      provider: gateway
      model: coder-model
      reasoning_effort: medium
      tools: {trollee: [ListIssues]}
      allowed_tools: {trollee: [ListIssues, GetIssue]}
`, 1)
	text = strings.Replace(text, "  reviewer:\n", `  reviewer:
    agent:
      harness: codex
      provider: gateway
      model: reviewer-model
      tools: {}
      allowed_tools: {trollee: [ListIssues]}
`, 1)
	return text + `
model_providers:
  gateway: {url: 'https://gateway.example/v1', api_key_env: MODEL_KEY}
mcp_servers:
  trollee:
    url: https://gateway.example/mcp/trollee
    bearer_token_env: TROLLEE_TOKEN
    tools: [ListIssues, GetIssue]
`
}

func TestAgentSettingsResolveAndFreeze(t *testing.T) {
	c, err := loadTestCatalog(t, configuredCatalog(t))
	require.NoError(t, err)
	inputs := map[string]string{"task_title": "task", "working_branch": "feat/task"}
	e, err := c.ResolveSubmission("job", "homelab", "software-change", inputs)
	require.NoError(t, err)
	coder := e.AgentSettings["implement"]
	require.Equal(t, "coder-model", coder.Model)
	require.Equal(t, "medium", coder.ReasoningEffort)
	require.Equal(t, "https://gateway.example/v1", coder.Provider.URL)
	require.Equal(t, "MODEL_KEY", coder.Provider.APIKeyEnv)
	require.Equal(t, []string{"ListIssues"}, coder.MCPServers["trollee"].Tools)
	require.Empty(t, e.AgentSettings["review"].MCPServers)
	// Detached catalog worker metadata and snapshots must not mutate later resolutions.
	workers := c.Workers()
	workers["coder"].Agent.Tools["trollee"][0] = "GetIssue"
	coder.MCPServers["trollee"].Tools[0] = "GetIssue"
	again, err := c.ResolveSubmission("job", "homelab", "software-change", inputs)
	require.NoError(t, err)
	require.Equal(t, []string{"ListIssues"}, again.AgentSettings["implement"].MCPServers["trollee"].Tools)
	require.Equal(t, e.Digest, again.Digest)
}

func TestAgentOverridesReplaceToolsAndChangeDigest(t *testing.T) {
	inputs := map[string]string{"task_title": "task", "working_branch": "feat/task"}
	var digests []string
	for _, override := range []string{"", "    agent: {model: step-model, reasoning_effort: high, tools: {}}\n", "    agent: {tools: {trollee: [GetIssue]}}\n"} {
		c, err := loadTestCatalog(t, configuredCatalog(t), strings.Replace(workflowFixture(t), "  - id: implement\n", "  - id: implement\n"+override, 1))
		require.NoError(t, err)
		e, err := c.ResolveSubmission("job", "homelab", "software-change", inputs)
		require.NoError(t, err)
		digests = append(digests, e.Digest)
		if strings.Contains(override, "step-model") {
			require.Equal(t, "step-model", e.AgentSettings["implement"].Model)
			require.Equal(t, "high", e.AgentSettings["implement"].ReasoningEffort)
			require.Empty(t, e.AgentSettings["implement"].MCPServers)
			raw, err := json.Marshal(e.Definition)
			require.NoError(t, err)
			require.Contains(t, string(raw), `"tools":{}`)
		}
		if strings.Contains(override, "GetIssue") {
			require.Equal(t, []string{"GetIssue"}, e.AgentSettings["implement"].MCPServers["trollee"].Tools)
		}
	}
	require.NotEqual(t, digests[0], digests[1])
	require.NotEqual(t, digests[0], digests[2])
}

func TestInvalidAgentConfigurationRejectedAtStartup(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"unknown provider", "provider: gateway", "provider: missing"},
		{"unknown server", "tools: {trollee: [ListIssues]}", "tools: {missing: [ListIssues]}"},
		{"disallowed default", "allowed_tools: {trollee: [ListIssues, GetIssue]}", "allowed_tools: {}"},
		{"unknown advertised tool", "allowed_tools: {trollee: [ListIssues, GetIssue]}", "allowed_tools: {trollee: [DeleteIssue]}"},
		{"unsupported harness", "harness: codex", "harness: claude"},
		{"invalid effort", "reasoning_effort: medium", "reasoning_effort: turbo"},
		{"credential URL", "https://gateway.example/v1", "https://user:secret@gateway.example/v1"},
		{"service credential", "api_key_env: MODEL_KEY", "api_key_env: API_SERVICE_TOKEN"},
		{"reserved environment", "bearer_token_env: TROLLEE_TOKEN", "bearer_token_env: HOME"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestCatalog(t, strings.Replace(configuredCatalog(t), tc.old, tc.replacement, 1))
			require.Error(t, err)
		})
	}
	for _, override := range []string{
		"agent: {tools: {trollee: [DeleteIssue]}}", "agent: {reasoning_effort: turbo}",
	} {
		_, err := loadTestCatalog(t, configuredCatalog(t), strings.Replace(workflowFixture(t), "  - id: implement\n", "  - id: implement\n    "+override+"\n", 1))
		require.Error(t, err)
	}
	_, err := loadTestCatalog(t, configuredCatalog(t), strings.Replace(workflowFixture(t), "  - id: checks\n", "  - id: checks\n    agent: {model: wrong}\n", 1))
	require.Error(t, err)
}

func TestDefaultFactoryFreezesRoleSettings(t *testing.T) {
	catalog, err := LoadCatalog("../../config/factory.yaml", "../../config/workflow-templates")
	require.NoError(t, err)
	snapshot, err := catalog.ResolveSubmission("configured-job", "briquettes-demo", "software-change", map[string]string{"task_title": "Use configured settings", "working_branch": "feat/configured-settings"})
	require.NoError(t, err)
	coder := snapshot.AgentSettings["implement"]
	require.NotNil(t, coder)
	require.Equal(t, "codex", coder.Harness)
	require.Equal(t, "gpt-6.1-sol", coder.Model)
	require.Equal(t, "medium", coder.ReasoningEffort)
	require.Equal(t, "https://service-01.example.invalid/llm/codex/v1", coder.Provider.URL)
	require.Equal(t, "CODEX_API_KEY", coder.Provider.APIKeyEnv)
	require.Equal(t, []string{"ListIssues"}, coder.MCPServers["trollee"].Tools)
	reviewer := snapshot.AgentSettings["review"]
	require.NotNil(t, reviewer)
	require.Equal(t, "gpt-6.1-sol", reviewer.Model)
	require.Equal(t, "medium", reviewer.ReasoningEffort)
	require.Empty(t, reviewer.MCPServers)
}
