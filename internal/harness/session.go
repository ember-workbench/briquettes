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

// prepareSession refreshes supported settings inside a new or retained private
// home. Retained files never select a conversation; only ResumeID does.
func (briquettes *Briquettes) prepareSession(dir string, retained bool) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 && !retained {
		return fmt.Errorf("agent session directory must be fresh")
	}
	for _, name := range []string{codexConfigFile, claudeSettingsFile, claudeManagedSettingsFile, claudeMCPFile} {
		destination := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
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
		if briquettes.backend == BackendClaude && (strings.HasPrefix(key, "ANTHROPIC_") || key == "CLAUDE_CODE_EFFORT_LEVEL") {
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
	key := briquettes.runtime.Provider.APIKeyEnv
	if briquettes.backend == BackendClaude {
		key = EnvClaudeAuthToken
		env = append(env, EnvClaudeBaseURL+"="+briquettes.runtime.Provider.URL)
		env = append(env, EnvClaudeAPIKey+"=")
	}
	env = append(env, key+"="+briquettes.apiKey)
	return env
}
