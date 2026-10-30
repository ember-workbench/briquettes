package events

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplicationExecutionStatePreservesLifecycle(t *testing.T) {
	for _, state := range []string{"queued", "running", "completed", "failed", "canceled", "timed_out", "terminated", "unknown"} {
		require.Equal(t, state, ApplicationExecutionState(state))
	}
	require.Equal(t, "running", ApplicationExecutionState("continued"), "a continued Temporal instance does not close its application execution")
}
