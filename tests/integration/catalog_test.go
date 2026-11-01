package integration

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func TestConfiguredRepositoryWithoutExecutions(t *testing.T) {
	requireIsolationStack(t)
	base := env("API_SERVICE_URL", "http://localhost:18000")
	response, err := http.Get(base + "/api/repositories")
	require.NoError(t, err)
	var catalog wire.RepositoryPage
	require.NoError(t, json.NewDecoder(response.Body).Decode(&catalog))
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.Equal(t, http.StatusOK, response.StatusCode)
	found := false
	for _, repository := range catalog.Items {
		if repository.ID == "unused" {
			found = true
			require.Equal(t, []string{"maintenance"}, repository.Workflows)
		}
	}
	require.True(t, found, "configuration must expose repositories before their first execution")
	response, err = http.Get(base + "/api/executions?repository=https%3A%2F%2Fgithub.com%2Fexample%2Funused.git")
	require.NoError(t, err)
	var jobs wire.ExecutionPage
	require.NoError(t, json.NewDecoder(response.Body).Decode(&jobs))
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.Empty(t, jobs.Items)
	response, err = http.Post(base+"/api/events", "application/json", nil)
	require.NoError(t, err)
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	require.Equal(t, http.StatusUnauthorized, response.StatusCode, "history intake stays protected")
}
