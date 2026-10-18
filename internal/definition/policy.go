package definition

import "github.com/ember-workbench/briquettes/internal/agent"

// EffectivePolicy layers step overrides over workflow defaults and built-in
// limits. Configuration validation rejects explicit zero values before this merge.
func EffectivePolicy(defaults, overrides StepPolicy) StepPolicy {
	p := StepPolicy{Timeout: DefaultActivityTimeout, ScheduleTimeout: DefaultScheduleTimeout, Attempts: DefaultActivityAttempts, MaxVisits: DefaultStepVisits, OnLimit: TerminalRoutePrefix + agent.OutcomeChangesRequested}
	for _, v := range []StepPolicy{defaults, overrides} {
		if v.Timeout != "" {
			p.Timeout = v.Timeout
		}
		if v.ScheduleTimeout != "" {
			p.ScheduleTimeout = v.ScheduleTimeout
		}
		if v.Attempts != 0 {
			p.Attempts = v.Attempts
		}
		if v.MaxVisits != 0 {
			p.MaxVisits = v.MaxVisits
		}
		if v.OnLimit != "" {
			p.OnLimit = v.OnLimit
		}
	}
	return p
}

const (
	MaxStepVisits           = 100
	MaxActivityAttempts     = 10
	DefaultActivityTimeout  = "15m"
	DefaultScheduleTimeout  = "45m"
	DefaultActivityAttempts = 2
	DefaultStepVisits       = 1
)
