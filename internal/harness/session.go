package harness

import (
	"fmt"
	"os"
	"path/filepath"
)

// prepareSession copies only the supported native settings into an empty home.
// It does not copy prior conversations or discover another persona’s home.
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
	for _, name := range []string{".codex/config.toml", ".claude/settings.json", ".claude/managed-settings.json", ".claude/mcp.json"} {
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
		if key == "HOME" || key == "CODEX_HOME" || key == "CLAUDE_CONFIG_DIR" {
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env, "HOME="+dir, "CODEX_HOME="+filepath.Join(dir, ".codex"), "CLAUDE_CONFIG_DIR="+filepath.Join(dir, ".claude"))
	if briquettes.config.KeyVariable != "" {
		env = append(env, briquettes.config.KeyVariable+"="+briquettes.config.APIKey)
	}
	if briquettes.config.Backend == "claude" && briquettes.config.BaseURL != "" {
		env = append(env, "ANTHROPIC_BASE_URL="+briquettes.config.BaseURL)
	}
	return env
}
