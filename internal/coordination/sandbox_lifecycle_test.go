package coordination

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// The workflow uses a disconnected Await, so its defensive error branch cannot
// normally be induced by external cancellation. Check its retained outcome here.
func TestSandboxPreparationDrainFailurePreservesMetadata(t *testing.T) {
	for _, status := range []string{"preparing", "prepared", "error", "deleting", "deleted", "", "unknown"} {
		t.Run(status, func(t *testing.T) {
			expires := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
			item := openItem()
			item.Sandbox = &workitems.Sandbox{Status: status, Error: "previous error", ExpiresAt: &expires}
			settleSandboxCleanup(&item, sandboxPreparationUnsettled)
			require.Equal(t, "error", item.Sandbox.Status)
			require.Equal(t,
				"Sandbox preparation did not settle; deletion was not attempted. Recorded expiration still applies.",
				item.Sandbox.Error,
			)
			require.Same(t, &expires, item.Sandbox.ExpiresAt)
		})
	}
}
