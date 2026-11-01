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
	base := env("API_SERVICE_URL", "http://localhost:18000")
	waitHealthy := func() {
		require.Eventually(t, func() bool {
			response, err := apiGet(base + "/api/health")
			if err != nil {
				return false
			}
			defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
			return response.StatusCode == http.StatusOK
		}, databaseOnlyAPIStartupTimeout, databaseOnlyAPIProbeInterval)
	}
	// Replace the actual API service with its existing database and an empty
	// service token; other settings and mounts retain the normal CI definition.
	override := filepath.Join(t.TempDir(), "api-database-only.yaml")
	require.NoError(t, os.WriteFile(override, []byte("services:\n  api:\n    environment:\n      API_TOKEN: ''\n"), 0600))
	t.Cleanup(func() { compose(t, "up", "-d", "--no-deps", "--force-recreate", "api"); waitHealthy() })
	original := strings.TrimSpace(compose(t, "ps", "-q", "api"))
	args := append(composeArgs(), "-f", override, "up", "-d", "--no-deps", "--force-recreate", "api")
	output, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, string(output))
	require.NotEqual(t, original, strings.TrimSpace(compose(t, "ps", "-q", "api")))
	waitHealthy()
	compose(t, "exec", "-T", "api", "sh", "-c", `test -n "$DATABASE_URL" && test -z "$API_TOKEN"`)
	response, err := apiGet(base + "/api/executions/database-only-probe/detail")
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	require.Equal(t, http.StatusNotFound, response.StatusCode, "stored run reads remain available independently of history capture")
}
