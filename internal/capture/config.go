package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/apiauth"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

const (
	EnvOutboxDirectory           = "HISTORY_OUTBOX_DIR"
	EnvOutboxCapacity            = "HISTORY_OUTBOX_CAPACITY_BYTES"
	DefaultOutboxDirectory       = "history-outbox"
	DefaultOutboxCapacity  int64 = 1 << 30
)

type Config struct {
	URL, Token, Directory string
	Capacity              int64
}

func (c Config) Enabled() bool { return c.URL != "" && c.Token != "" }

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
