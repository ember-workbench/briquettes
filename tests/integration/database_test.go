package integration

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	databaseOnlyAPIStartupTimeout = 30 * time.Second
	databaseOnlyAPIProbeInterval  = 100 * time.Millisecond
)

func TestAPIStartsWithServiceDatabaseWithoutHistory(t *testing.T) {
	requireIsolationStack(t)
	base := env("FACTORY_URL", "http://localhost:18000")
	waitHealthy := func() {
		require.Eventually(t, func() bool {
			response, err := http.Get(base + "/health")
			if err != nil {
				return false
			}
			defer response.Body.Close()
			return response.StatusCode == http.StatusOK
		}, databaseOnlyAPIStartupTimeout, databaseOnlyAPIProbeInterval)
	}
	// Replace the actual API service with its existing database and an empty
	// ingestion token; other settings and mounts retain the normal CI definition.
	override := filepath.Join(t.TempDir(), "api-database-only.yaml")
	require.NoError(t, os.WriteFile(override, []byte("services:\n  api:\n    environment:\n      HISTORY_INGEST_TOKEN: ''\n"), 0600))
	t.Cleanup(func() { compose(t, "up", "-d", "--no-deps", "--force-recreate", "api"); waitHealthy() })
	original := strings.TrimSpace(compose(t, "ps", "-q", "api"))
	args := append(composeArgs(), "-f", override, "up", "-d", "--no-deps", "--force-recreate", "api")
	output, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, string(output))
	require.NotEqual(t, original, strings.TrimSpace(compose(t, "ps", "-q", "api")))
	waitHealthy()
	compose(t, "exec", "-T", "api", "sh", "-c", `test -n "$DATABASE_URL" && test -z "$HISTORY_INGEST_TOKEN"`)
	response, err := http.Get(base + "/jobs/database-only-probe/history")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, response.StatusCode, "history stays disabled while the API service database remains configured")
}
