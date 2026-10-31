package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHarnessExecutionSettingsFreezeAndDetach(t *testing.T) {
	for _, tc := range []struct{ name, harness, settings, field, want string }{
		{"codex defaults", "codex", "", "codex", `{"approval_policy":"never","sandbox_mode":"danger-full-access","multi_agent":true}`},
		{"codex custom", "codex", "    settings: {approval_policy: on-request, sandbox_mode: read-only, multi_agent: false}\n", "codex", `{"approval_policy":"on-request","sandbox_mode":"read-only","multi_agent":false}`},
		{"claude defaults", "claude", "", "claude", `{"tools":["default"],"permission_mode":"bypassPermissions"}`},
		{"claude custom", "claude", "    settings: {tools: [Read, Agent], permission_mode: dontAsk}\n", "claude", `{"tools":["Read","Agent"],"permission_mode":"dontAsk"}`},
		{"claude disabled", "claude", "    settings: {tools: [], permission_mode: dontAsk}\n", "claude", `{"tools":[],"permission_mode":"dontAsk"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			factory := strings.Replace(configuredCatalog(t), "    type: codex\n", "    type: "+tc.harness+"\n"+tc.settings, 1)
			catalog, err := loadTestCatalog(t, factory)
			require.NoError(t, err)
			inputs := map[string]string{"task_title": "task", "working_branch": "feat/task"}
			snapshot, err := catalog.ResolveSubmission("job", "homelab", "software-change", inputs)
			require.NoError(t, err)
			data, err := json.Marshal(snapshot.AgentSettings["implement"])
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(data, &fields))
			require.JSONEq(t, tc.want, string(fields[tc.field]))
			// Earlier snapshots cannot mutate reusable harness settings.
			require.NoError(t, json.Unmarshal([]byte(`{"claude":{"tools":["Bash"]},"codex":{"sandbox_mode":"workspace-write"}}`), snapshot.AgentSettings["implement"]))
			again, err := catalog.ResolveSubmission("job", "homelab", "software-change", inputs)
			require.NoError(t, err)
			after, err := json.Marshal(again.AgentSettings["implement"])
			require.NoError(t, err)
			require.JSONEq(t, string(data), string(after))
			require.Equal(t, snapshot.Digest, again.Digest)
		})
	}
}

func TestHarnessExecutionSettingsRejectInvalidPolicy(t *testing.T) {
	for _, settings := range []string{
		"settings: {sandbox_mode: unsafe}", "settings: {approval_policy: always}",
		"settings: {tools: [default]}",
	} {
		_, err := loadTestCatalog(t, strings.Replace(configuredCatalog(t), "    type: codex\n", "    type: codex\n    "+settings+"\n", 1))
		require.Error(t, err, settings)
	}
	for _, settings := range []string{
		"settings: {permission_mode: unsafe}", "settings: {tools: [Read, Read]}",
		"settings: {tools: [default, Bash]}", "settings: {tools: ['Read,Agent']}",
		"settings: {multi_agent: false}",
	} {
		_, err := loadTestCatalog(t, strings.Replace(configuredCatalog(t), "    type: codex\n", "    type: claude\n    "+settings+"\n", 1))
		require.Error(t, err, settings)
	}
	// Native execution policy belongs to harness configuration, not workflow steps.
	workflow := strings.Replace(workflowFixture(t), "  - id: implement\n", "  - id: implement\n    agent_overrides: {codex: {sandbox_mode: danger-full-access}}\n", 1)
	_, err := loadTestCatalog(t, configuredCatalog(t), workflow)
	require.Error(t, err)
}
