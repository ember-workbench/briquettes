package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNamedHarnessIsReusedWithIndependentAgentModels(t *testing.T) {
	factory := strings.Replace(configuredCatalog(t), "harness: inspection", "harness: standard", 1)
	c, err := loadTestCatalog(t, factory)
	require.NoError(t, err)
	snapshot, err := c.ResolveSubmission("job", "homelab", "software-change", map[string]string{
		"task_title": "task", "working_branch": "feat/task",
	})
	require.NoError(t, err)
	implementation := snapshot.AgentSettings["implement"]
	review := snapshot.AgentSettings["review"]
	data, err := json.Marshal(snapshot.AgentSettings)
	require.NoError(t, err)
	var selected map[string]struct {
		HarnessName  string `json:"harness_name"`
		Instructions string `json:"instructions"`
	}
	require.NoError(t, json.Unmarshal(data, &selected))
	require.Equal(t, "standard", selected["implement"].HarnessName)
	require.Equal(t, "standard", selected["review"].HarnessName)
	require.Equal(t, "codex", implementation.Harness)
	require.Equal(t, "coder-model", implementation.Model)
	require.Equal(t, "reviewer-model", review.Model)
	require.Equal(t, "Make focused changes.", selected["implement"].Instructions)
	require.Equal(t, "Explain review findings with evidence.", selected["review"].Instructions)
	require.Equal(t, []string{"ListIssues"}, review.MCPServers["trollee"].Tools)
	implementation.MCPServers["trollee"].Tools[0] = "GetIssue"
	require.Equal(t, []string{"ListIssues"}, review.MCPServers["trollee"].Tools)
}

func TestNamedCompositionRejectsInvalidReferences(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"agent harness", "harness: standard", "harness: absent"},
		{"agent provider", "provider: gateway", "provider: absent"},
		{"unused harness settings", "harnesses:", "harnesses:\n  unused: {type: codex, settings: {sandbox_mode: invalid}}"},
		{"unused agent reference", "agents:", "agents:\n  unused: {harness: absent, provider: gateway, model: unused}"},
		{"removed worker defaults", "  coder:\n", "  coder:\n    agent: {harness: standard, provider: gateway, model: unused}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestCatalog(t, strings.Replace(configuredCatalog(t), tc.old, tc.replacement, 1))
			require.Error(t, err)
		})
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"missing agent", "    agent: implementer\n", ""},
		{"unknown agent", "agent: implementer", "agent: absent"},
		{"removed inline object", "agent: implementer", "agent: {model: other}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestCatalog(t, configuredCatalog(t), strings.Replace(workflowFixture(t), tc.old, tc.replacement, 1))
			require.Error(t, err)
		})
	}
}
