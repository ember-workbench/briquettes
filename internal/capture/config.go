package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

const (
	// EnvOutboxDirectory names the private capture outbox directory setting.
	EnvOutboxDirectory = "HISTORY_OUTBOX_DIR"
	// EnvOutboxCapacity names the private outbox byte-quota setting.
	EnvOutboxCapacity = "HISTORY_OUTBOX_CAPACITY_BYTES"
	// DefaultOutboxDirectory is the worker-root-relative directory for retained capture originals.
	DefaultOutboxDirectory = "history-outbox"
	// DefaultOutboxCapacity bounds retained outbox bytes when no explicit quota is supplied.
	DefaultOutboxCapacity int64 = 1 << 30
)

// Config contains the worker's API publication and private outbox settings.
type Config struct {
	URL, Token, Directory string
	Capacity              int64
}

// Enabled reports whether both publication endpoint and credential are configured.
func (c Config) Enabled() bool { return c.URL != "" && c.Token != "" }

// LoadConfig reads publication/outbox settings and rejects incomplete or invalid configuration.
func LoadConfig(workspaceRoot string) (Config, error) {
	c := Config{URL: os.Getenv(factoryclient.EnvServiceURL), Token: os.Getenv(apiauth.EnvServiceToken), Directory: os.Getenv(EnvOutboxDirectory), Capacity: DefaultOutboxCapacity}
	if (c.URL == "") != (c.Token == "") {
		return Config{}, fmt.Errorf("%s and %s must be configured together", factoryclient.EnvServiceURL, apiauth.EnvServiceToken)
	}
	if c.Directory == "" {
		c.Directory = filepath.Join(workspaceRoot, DefaultOutboxDirectory)
	}
	if value := os.Getenv(EnvOutboxCapacity); value != "" {
		capacity, err := strconv.ParseInt(value, 10, 64)
		if err != nil || capacity <= 0 {
			return Config{}, fmt.Errorf("%s must be a positive byte count", EnvOutboxCapacity)
		}
		c.Capacity = capacity
	}
	return c, nil
}
