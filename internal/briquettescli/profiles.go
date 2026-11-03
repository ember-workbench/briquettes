package briquettescli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

const (
	defaultProfile         = "default"
	profileConfigEnv       = "MR_CONFIG"
	selectedProfileEnv     = "MR_PROFILE"
	profileConfigDirectory = "briquettes"
	profileConfigFilename  = "config.json"
	userConfigDirectory    = ".config"
	xdgConfigHomeEnv       = "XDG_CONFIG_HOME"
	profileConfigLimit     = 1 << 20
	profileDirectoryMode   = 0700
	profileFileMode        = 0600
)

type connectionProfile struct {
	URL      string `json:"url"`
	TokenEnv string `json:"token_env,omitempty"`
}
type profileConfig struct {
	ActiveProfile string                       `json:"active_profile"`
	Profiles      map[string]connectionProfile `json:"profiles"`
}

func profileConfigPath() (string, error) {
	if path := os.Getenv(profileConfigEnv); path != "" {
		return path, nil
	}
	directory := os.Getenv(xdgConfigHomeEnv)
	if directory != "" && !filepath.IsAbs(directory) {
		return "", fmt.Errorf("XDG_CONFIG_HOME must be an absolute path")
	}
	if directory == "" {
		var err error
		if runtime.GOOS == "windows" {
			directory, err = os.UserConfigDir()
		} else {
			var home string
			home, err = os.UserHomeDir()
			directory = filepath.Join(home, userConfigDirectory)
		}
		if err != nil {
			return "", fmt.Errorf("find config directory: %w", err)
		}
	}

	return filepath.Join(directory, profileConfigDirectory, profileConfigFilename), nil
}

func loadProfiles() (profileConfig, string, error) {
	config := profileConfig{ActiveProfile: defaultProfile, Profiles: map[string]connectionProfile{defaultProfile: {URL: defaultAPIServiceURL}}}
	path, err := profileConfigPath()
	if err != nil {
		return config, "", err
	}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return config, path, nil
	}
	if err != nil {
		return config, path, fmt.Errorf("open profile config: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, profileConfigLimit+1))
	if err != nil {
		return config, path, err
	}
	if len(data) > profileConfigLimit {
		return config, path, fmt.Errorf("profile config exceeds %d bytes", profileConfigLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, path, fmt.Errorf("decode profile config %s: %w", path, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return config, path, fmt.Errorf("profile config must contain one JSON object")
	}
	if config.ActiveProfile == "" {
		config.ActiveProfile = defaultProfile
	}
	if config.Profiles == nil {
		config.Profiles = map[string]connectionProfile{defaultProfile: {URL: defaultAPIServiceURL}}
	}
	return config, path, nil
}

func saveProfiles(path string, config profileConfig) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), profileDirectoryMode); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if err := file.Chmod(profileFileMode); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("save profile config: %w", err)
	}
	return nil
}

func (o *commandOptions) resolveConnection() error {
	config, _, err := loadProfiles()
	if err != nil {
		return err
	}
	name := o.profile
	if name == "" {
		name = os.Getenv(selectedProfileEnv)
	}
	if name == "" {
		name = config.ActiveProfile
	}
	profile, ok := config.Profiles[name]
	if !ok {
		return fmt.Errorf("unknown profile %q; use mr profile list", name)
	}
	if o.url == "" {
		o.url = os.Getenv(factoryclient.EnvServiceURL)
	}
	if o.url == "" {
		o.url = profile.URL
	}
	if o.url == "" {
		o.url = defaultAPIServiceURL
	}
	tokenEnv := profile.TokenEnv
	if tokenEnv == "" {
		tokenEnv = apiauth.EnvServiceToken
	}
	o.token = os.Getenv(tokenEnv)
	return nil
}

func profileCommand(command string, o *commandOptions, out io.Writer) error {
	config, path, err := loadProfiles()
	if err != nil {
		return err
	}
	name := o.profile
	if name == "" {
		name = defaultProfile
	}
	switch command {
	case "profile set":
		if o.url == "" {
			return fmt.Errorf("--url is required")
		}
		if _, err := newExecutionClient(o.url, false); err != nil {
			return err
		}
		if o.tokenEnv != "" && !validEnvName(o.tokenEnv) {
			return fmt.Errorf("--token-env must be an environment variable name")
		}
		config.Profiles[name] = connectionProfile{URL: o.url, TokenEnv: o.tokenEnv}
		if err := saveProfiles(path, config); err != nil {
			return err
		}
		return writeOutput(out, config.Profiles[name], o.jsonOutput)
	case "profile use":
		if _, ok := config.Profiles[name]; !ok {
			return fmt.Errorf("unknown profile %q", name)
		}
		config.ActiveProfile = name
		if err := saveProfiles(path, config); err != nil {
			return err
		}
		return writeOutput(out, map[string]string{"active_profile": name}, o.jsonOutput)
	case "profile get":
		if o.profile == "" {
			name = config.ActiveProfile
		}
		profile, ok := config.Profiles[name]
		if !ok {
			return fmt.Errorf("unknown profile %q", name)
		}
		return writeOutput(out, profile, o.jsonOutput)
	case "profile list":
		return writeOutput(out, struct {
			profileConfig
			ConfigFile string `json:"config_file"`
		}{config, path}, o.jsonOutput)
	}
	return fmt.Errorf("unknown profile action")
}

func validEnvName(name string) bool {
	for i, r := range name {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return name != ""
}
