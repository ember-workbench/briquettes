package integration

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
)

func TestComposeUsesRemoteFixtureDefinition(t *testing.T) {
	t.Setenv("FACTORY_COMPOSE_PROJECT", "isolated-ci-123")
	t.Setenv("FACTORY_COMPOSE_FILES", "../ci/compose.yaml")
	want := []string{"compose", "-p", "isolated-ci-123", "-f", "../ci/compose.yaml", "restart", "development"}
	if got := composeArgs("restart", "development"); !reflect.DeepEqual(got, want) {
		t.Fatalf("remote test control used host bind-mount definition: %v", got)
	}
}

func TestComposeArtifactIsolation(t *testing.T) {
	for _, name := range []string{"../../compose.yaml", "../ci/compose.yaml"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(name)
			require.NoError(t, err)
			var document struct {
				Services map[string]struct {
					Volumes     []string          `yaml:"volumes"`
					Environment map[string]string `yaml:"environment"`
				} `yaml:"services"`
			}
			require.NoError(t, yaml.Unmarshal(data, &document))
			require.Contains(t, document.Services["api"].Volumes, "artifacts:/artifacts")
			for service := range document.Services {
				for _, volume := range document.Services[service].Volumes {
					if service != "api" {
						require.NotContains(t, volume, "artifacts", service+" must not mount API storage")
					}
				}
				if service != "api" {
					require.NotEqual(t, "/artifacts", document.Services[service].Environment["ARTIFACT_DIR"])
				}
			}
			if name == "../../compose.yaml" {
				for i := 0; i < 4; i++ {
					worker := fmt.Sprintf("development-%d", i)
					require.Contains(t, document.Services[worker].Volumes, worker+"-workspaces:/workspaces")
					for _, mount := range document.Services[worker].Volumes {
						require.NotContains(t, mount, "workspace-ssh", "agents must not mount transfer keys")
					}
				}
			} else {
				require.Contains(t, document.Services["development"].Volumes, "development-workspaces:/workspaces")
			}
			require.NotContains(t, document.Services, "coder")
			require.NotContains(t, document.Services, "reviewer")
		})
	}
}

func TestReportRecoveryFixtureContract(t *testing.T) {
	catalog, err := workflowcatalog.Load("config/factory.yaml", "config/workflow-templates", testRegistry(t))
	require.NoError(t, err)
	parsed, ok := catalog.Template("report-recovery")
	require.True(t, ok)
	require.Len(t, parsed.Steps, 1)
	require.Equal(t, "report", parsed.Steps[0].ID)
	_, err = catalog.ResolveSubmission("report-fixture", "project", "report-recovery", map[string]string{"task_title": "investigate accepted-report recovery"})
	require.NoError(t, err)
}

func TestComposeUsesAPIServiceDatabase(t *testing.T) {
	for _, name := range []string{"../../compose.yaml", "../ci/compose.yaml"} {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		var document struct {
			Services map[string]struct {
				Environment map[string]string `yaml:"environment"`
			} `yaml:"services"`
		}
		require.NoError(t, yaml.Unmarshal(data, &document))
		require.Contains(t, document.Services, "api-db")
		require.NotContains(t, document.Services, "history-db")
		for _, name := range []string{"api", "migrate"} {
			settings := document.Services[name].Environment
			require.NotEmpty(t, settings["DATABASE_URL"])

		}
	}
}
