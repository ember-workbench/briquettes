package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExecutionPoliciesResolveAndDetach(t *testing.T) {
	for _, tc := range []struct {
		name, harness, want string
		codex               *CodexOptions
		claude              *ClaudeOptions
	}{
		{name: "codex defaults", harness: "codex", want: `{"approval_policy":"never","sandbox_mode":"danger-full-access","multi_agent":true}`},
		{name: "codex explicit false", harness: "codex", codex: &CodexOptions{ApprovalPolicy: "on-request", SandboxMode: "read-only", MultiAgent: new(false)}, want: `{"approval_policy":"on-request","sandbox_mode":"read-only","multi_agent":false}`},
		{name: "claude defaults", harness: "claude", want: `{"tools":["default"],"permission_mode":"bypassPermissions"}`},
		{name: "claude named tools", harness: "claude", claude: &ClaudeOptions{Tools: []string{"Read", "Agent"}, PermissionMode: "dontAsk"}, want: `{"tools":["Read","Agent"],"permission_mode":"dontAsk"}`},
		{name: "claude disabled tools", harness: "claude", claude: &ClaudeOptions{Tools: []string{}, PermissionMode: "dontAsk"}, want: `{"tools":[],"permission_mode":"dontAsk"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker := Worker{Harness: tc.harness, Provider: "gateway", Model: "model", Codex: tc.codex, Claude: tc.claude}
			runtime, err := Resolve(worker, nil, map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}, nil)
			require.NoError(t, err)
			var policy any
			if tc.harness == "codex" {
				policy = runtime.Codex
				require.Nil(t, runtime.Claude)
				if worker.Codex != nil {
					worker.Codex.SandboxMode = "workspace-write"
					*worker.Codex.MultiAgent = true
				}
			} else {
				policy = runtime.Claude
				require.Nil(t, runtime.Codex)
				if worker.Claude != nil {
					worker.Claude.Tools = append(worker.Claude.Tools, "Bash")
					worker.Claude.PermissionMode = "plan"
				}
			}
			encoded, err := json.Marshal(policy)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(encoded), "resolved policy must be detached from worker configuration")
			require.NoError(t, runtime.Validate())
		})
	}
}

func TestExecutionPolicyRejectsUnsupportedSettings(t *testing.T) {
	for _, tc := range []struct {
		name, harness string
		codex         *CodexOptions
		claude        *ClaudeOptions
	}{
		{name: "codex sandbox", harness: "codex", codex: &CodexOptions{SandboxMode: "unsafe"}},
		{name: "codex approval", harness: "codex", codex: &CodexOptions{ApprovalPolicy: "always"}},
		{name: "claude on codex", harness: "codex", claude: &ClaudeOptions{Tools: []string{"default"}}},
		{name: "claude permissions", harness: "claude", claude: &ClaudeOptions{PermissionMode: "unsafe"}},
		{name: "duplicate claude tools", harness: "claude", claude: &ClaudeOptions{Tools: []string{"Read", "Read"}}},
		{name: "mixed claude defaults", harness: "claude", claude: &ClaudeOptions{Tools: []string{"default", "Bash"}}},
		{name: "comma joined tools", harness: "claude", claude: &ClaudeOptions{Tools: []string{"Read,Agent"}}},
		{name: "codex on claude", harness: "claude", codex: &CodexOptions{MultiAgent: new(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Resolve(Worker{Harness: tc.harness, Provider: "gateway", Model: "model", Codex: tc.codex, Claude: tc.claude}, nil, map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}, nil)
			require.Error(t, err)
		})
	}
}
