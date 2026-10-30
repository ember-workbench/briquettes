package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
)

const (
	envSessionHome            = "HOME"
	envCodexHome              = "CODEX_HOME"
	envClaudeConfigDirectory  = "CLAUDE_CONFIG_DIR"
	codexConfigDirectory      = ".codex"
	claudeConfigDirectory     = ".claude"
	codexConfigFile           = codexConfigDirectory + "/config.toml"
	claudeSettingsFile        = claudeConfigDirectory + "/settings.json"
	claudeManagedSettingsFile = claudeConfigDirectory + "/managed-settings.json"
	claudeMCPFile             = claudeConfigDirectory + "/mcp.json"
)

// prepareSession copies only the supported native settings into an empty home.
// It does not copy prior conversations or discover another worker’s home.
func (briquettes *Briquettes) prepareSession(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("agent session directory must be fresh")
	}
	for _, name := range []string{codexConfigFile, claudeSettingsFile, claudeManagedSettingsFile, claudeMCPFile} {
		destination := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		if briquettes.config.NativeConfigDir == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(briquettes.config.NativeConfigDir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(destination, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (briquettes *Briquettes) sessionEnvironment(dir string) []string {
	allowed := []string{"PATH", "LANG", "LC_ALL", "TZ", "TMPDIR", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS"}
	allowed = append(allowed, briquettes.config.PassEnv...)
	env := []string{}
	for _, key := range allowed {
		if briquettes.config.runtimeConfigured && (strings.HasPrefix(key, "ANTHROPIC_") || key == "CLAUDE_CODE_EFFORT_LEVEL") {
			continue
		}
		if key == apiauth.EnvToken || key == apiauth.EnvServiceToken || key == envSessionHome || key == envCodexHome || key == envClaudeConfigDirectory {
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env, envSessionHome+"="+dir, envCodexHome+"="+filepath.Join(dir, codexConfigDirectory), envClaudeConfigDirectory+"="+filepath.Join(dir, claudeConfigDirectory))
	if briquettes.config.KeyVariable != "" {
		env = append(env, briquettes.config.KeyVariable+"="+briquettes.config.APIKey)
	}
	if briquettes.config.Backend == BackendClaude && briquettes.config.BaseURL != "" {
		env = append(env, EnvClaudeBaseURL+"="+briquettes.config.BaseURL)
	}
	if briquettes.config.runtimeConfigured {
		env = append(env, EnvClaudeAPIKey+"=")
	}
	return env
}
