package definition

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEffectivePolicyOwnership(t *testing.T) {
	require.Equal(t, StepPolicy{Timeout: "15m", ScheduleTimeout: "45m", Attempts: 2, MaxVisits: 1, OnLimit: "end:changes_requested"}, EffectivePolicy(StepPolicy{}, StepPolicy{}))
	defaults := StepPolicy{Timeout: "5m", ScheduleTimeout: "20m", Attempts: 4, MaxVisits: 3, OnLimit: "end:done"}
	overrides := StepPolicy{Timeout: "2m", Attempts: 1}
	require.Equal(t, StepPolicy{Timeout: "2m", ScheduleTimeout: "20m", Attempts: 1, MaxVisits: 3, OnLimit: "end:done"}, EffectivePolicy(defaults, overrides))
	require.Equal(t, 4, defaults.Attempts)
	require.Equal(t, 1, overrides.Attempts)
}
