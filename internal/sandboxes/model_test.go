package sandboxes

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMissingSandboxIdentityPreservesExpiration(t *testing.T) {
	for _, status := range []string{"preparing", "prepared", "error", "deleting", "deleted", "", "unknown"} {
		t.Run(status, func(t *testing.T) {
			expires := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
			sandbox := &Summary{Status: Status(status), Error: "previous error", ExpiresAt: &expires}
			sandbox.SettleCleanup(IdentityMissing)
			require.Equal(t, "error", string(sandbox.Status))
			require.Equal(t,
				"Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies.",
				sandbox.Error,
			)
			require.Same(t, &expires, sandbox.ExpiresAt)
		})
	}
}

func TestSandboxClosureSupersedesLateReadiness(t *testing.T) {
	t.Parallel()
	var sandbox *Summary
	require.False(t, sandbox.BeginCleanup())
	sandbox = &Summary{Status: StatusPreparing}

	require.True(t, sandbox.BeginCleanup())
	require.False(t, sandbox.SettlePreparation(""))
	require.Equal(t, "deleting", string(sandbox.Status))
	sandbox.SettleCleanup(DeletionConfirmed)
	require.Equal(t, "deleted", string(sandbox.Status))
	require.False(t, sandbox.BeginCleanup())
}
