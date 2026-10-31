package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestFreezeWorkspaceConfiguration(t *testing.T) {
	c := testCatalog(t)
	snapshot, err := c.Resolve("example", "software-change", jobInputs())
	require.NoError(t, err)
	require.Equal(t, "coder", snapshot.Definition.Workspaces["coder-files"].Worker)
	require.Equal(t, "coder-files", snapshot.Definition.Steps[1].Workspace)
	require.Equal(t, "fresh", snapshot.Definition.Steps[1].Conversation)
	digest := snapshot.Digest
	source := c.workflows["software-change"]
	source.Workspaces["coder-files"] = definition.Workspace{Worker: "other"}
	source.Steps[1].Workspace = "changed"
	source.Steps[1].Conversation = "resume"
	require.Equal(t, "coder", snapshot.Definition.Workspaces["coder-files"].Worker)
	require.Equal(t, "coder-files", snapshot.Definition.Steps[1].Workspace)
	require.Equal(t, "fresh", snapshot.Definition.Steps[1].Conversation)
	require.Equal(t, digest, snapshot.Digest)
}
