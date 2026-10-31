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
			h := Harness{Type: tc.harness}
			if tc.codex != nil {
				h.Settings, _ = json.Marshal(tc.codex)
			}
			if tc.claude != nil {
				h.Settings, _ = json.Marshal(tc.claude)
			}
			runtime, err := Resolve(Agent{Harness: "standard", Provider: "gateway", Model: "model"}, h, nil, map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}, nil)
			require.NoError(t, err)
			var policy any
			if tc.harness == "codex" {
				policy = runtime.Codex
				require.Nil(t, runtime.Claude)
			} else {
				policy = runtime.Claude
				require.Nil(t, runtime.Codex)
			}
			encoded, err := json.Marshal(policy)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(encoded), "resolved policy must be detached from harness configuration")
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
			h := Harness{Type: tc.harness}
			if tc.codex != nil {
				h.Settings, _ = json.Marshal(tc.codex)
			}
			if tc.claude != nil {
				h.Settings, _ = json.Marshal(tc.claude)
			}
			_, err := Resolve(Agent{Harness: "standard", Provider: "gateway", Model: "model"}, h, nil, map[string]Provider{"gateway": {URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}}, nil)
			require.Error(t, err)
		})
	}
}
