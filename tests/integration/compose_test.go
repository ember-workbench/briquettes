package integration

import (
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	"os"
	"reflect"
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
