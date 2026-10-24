package integration

import (
	"encoding/json"
	"net/http"
	"testing"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
)

func TestConfiguredRepositoryWithoutExecutions(t *testing.T) {
	requireIsolationStack(t)
	base := env("API_SERVICE_URL", "http://localhost:18000")
	response, err := http.Get(base + "/api/repositories")
	require.NoError(t, err)
	var catalog wire.RepositoryPage
	require.NoError(t, json.NewDecoder(response.Body).Decode(&catalog))
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	found := false
	for _, repository := range catalog.Items {
		if repository.Id == "unused" {
			found = true
			require.Equal(t, []string{"maintenance"}, repository.Workflows)
		}
	}
	require.True(t, found, "configuration must expose repositories before their first execution")
	response, err = http.Get(base + "/api/jobs?repository=https%3A%2F%2Fgithub.com%2Fexample%2Funused.git")
	require.NoError(t, err)
	var jobs wire.JobPage
	require.NoError(t, json.NewDecoder(response.Body).Decode(&jobs))
	response.Body.Close()
	require.Empty(t, jobs.Items)
	response, err = http.Post(base+"/api/internal/history/records", "application/json", nil)
	require.NoError(t, err)
	response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode, "history intake stays protected")
}
