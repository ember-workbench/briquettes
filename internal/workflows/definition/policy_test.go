package definition

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEffectivePolicyOwnership(t *testing.T) {
	require.Equal(t, StepPolicy{Timeout: "15m", ScheduleTimeout: "45m", Attempts: 2, MaxVisits: 1}, EffectivePolicy(StepPolicy{}, StepPolicy{}))
	defaults := StepPolicy{Timeout: "5m", ScheduleTimeout: "20m", Attempts: 4, MaxVisits: 3, OnLimit: "end:done"}
	overrides := StepPolicy{Timeout: "2m", Attempts: 1}
	require.Equal(t, StepPolicy{Timeout: "2m", ScheduleTimeout: "20m", Attempts: 1, MaxVisits: 3, OnLimit: "end:done"}, EffectivePolicy(defaults, overrides))
	require.Equal(t, 4, defaults.Attempts)
	require.Equal(t, 1, overrides.Attempts)
}

func TestMissingEffectiveLimitDestination(t *testing.T) {
	_, err := Parse([]byte("schema_version: 1\nname: test\nstart: a\noutcomes: [changes_requested]\nsteps:\n- id: a\n  operation: custom\n  worker: worker\n  routes: {completed: 'end:changes_requested'}\n"))
	require.Error(t, err)
}

func TestNonCIPollOutcome(t *testing.T) {
	d, err := Parse([]byte("schema_version: 1\nname: approval\nstart: a\noutcomes: [done]\ndefaults: {on_limit: 'end:done'}\nsteps:\n- id: a\n  operation: custom\n  worker: worker\n  poll: {outcome: awaiting_approval, interval: 1s, timeout: 1m}\n  routes: {completed: 'end:done'}\n"))
	require.NoError(t, err)
	require.Equal(t, "awaiting_approval", d.Steps[0].Poll.Outcome)
}
