package harness

import "testing"

func TestLoadConfigSelectsBackendEnvironment(t *testing.T) {
	for _, test := range []struct{ backend, wantBackend, wantKey, wantURL string }{
		{"", "codex", "codex-test-key", "https://codex.example/v1"},
		{"codex", "codex", "codex-test-key", "https://codex.example/v1"},
		{"claude", "claude", "claude-test-key", "https://claude.example"},
	} {
		t.Run(test.backend, func(t *testing.T) {
			t.Setenv("AGENT_BACKEND", test.backend)
			t.Setenv("AGENT_MODEL", "test-model")
			t.Setenv("CODEX_API_KEY", "codex-test-key")
			t.Setenv("OPENAI_BASE_URL", "https://codex.example/v1")
			t.Setenv("ANTHROPIC_API_KEY", "claude-test-key")
			t.Setenv("ANTHROPIC_BASE_URL", "https://claude.example")
			t.Setenv("CODEX_VERSION", "0.162.1")
			t.Setenv("CLAUDE_VERSION", "2.1.287")
			t.Setenv("CODEX_EXTERNAL_SANDBOX", "true")
			config, err := LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if config.Backend != test.wantBackend || config.APIKey != test.wantKey || config.BaseURL != test.wantURL || config.Model != "test-model" || !config.ExternalSandbox {
				t.Fatal("incorrect backend environment mapping")
			}
			expectedVariable := "CODEX_API_KEY"
			if test.backend == "claude" {
				expectedVariable = "ANTHROPIC_API_KEY"
			}
			if config.KeyVariable != expectedVariable {
				t.Fatal("incorrect session key variable", config.KeyVariable)
			}
			wantVersion := "0.162.1"
			if test.backend == "claude" {
				wantVersion = "2.1.287"
			}
			if config.CLIVersion != wantVersion {
				t.Fatal("incorrect backend CLI version", config.CLIVersion)
			}
		})
	}
}
