package integration

import (
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestComposeUsesRemoteFixtureDefinition(t *testing.T) {
	t.Setenv("FACTORY_COMPOSE_PROJECT", "isolated-ci-123")
	t.Setenv("FACTORY_COMPOSE_FILES", "../ci/compose.yaml")
	want := []string{"compose", "-p", "isolated-ci-123", "-f", "../ci/compose.yaml", "restart", "coder"}
	if got := composeArgs("restart", "coder"); !reflect.DeepEqual(got, want) {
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
			for _, service := range []string{"coder", "reviewer", "github", "orchestrator"} {
				for _, volume := range document.Services[service].Volumes {
					require.NotContains(t, volume, "artifacts", service+" must not mount API storage")
				}
				require.NotEqual(t, "/artifacts", document.Services[service].Environment["ARTIFACT_DIR"])
			}
			require.Contains(t, document.Services["coder"].Volumes, "coder-workspaces:/workspaces")
			require.Contains(t, document.Services["reviewer"].Volumes, "reviewer-workspaces:/workspaces")
		})
	}
}

func TestReportRecoveryFixtureContract(t *testing.T) {
	data, err := os.ReadFile("../fixtures/slug-project/.midnight/workflows/report-recovery/workflow.yaml")
	require.NoError(t, err)
	parsed, err := definition.Parse(data)
	require.NoError(t, err)
	require.Len(t, parsed.Steps, 1)
	require.Equal(t, "report", parsed.Steps[0].ID)
	workers, err := definition.LoadWorkers("../../config/workers")
	require.NoError(t, err)
	inputs := map[string]string{"repository": "https://github.com/example/project.git", "base_branch": "main", "task": "investigate accepted-report recovery"}
	require.NoError(t, definition.ValidateLocator("report-recovery", inputs["repository"], inputs["base_branch"]))
	_, err = definition.Resolve("report-fixture", "report-recovery", inputs, parsed, definition.WorkflowSource{Repository: inputs["repository"], BaseBranch: "main", Commit: strings.Repeat("a", 40), Path: ".midnight/workflows/report-recovery/workflow.yaml"}, workers)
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
