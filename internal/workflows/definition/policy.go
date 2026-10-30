package definition

// EffectivePolicy layers step overrides over workflow defaults and built-in
// limits. Configuration validation rejects explicit zero values before this merge.
func EffectivePolicy(defaults, overrides StepPolicy) StepPolicy {
	p := StepPolicy{Timeout: DefaultActivityTimeout, ScheduleTimeout: DefaultScheduleTimeout, Attempts: DefaultActivityAttempts, MaxVisits: DefaultStepVisits}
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
	// MaxStepVisits bounds configured entries into one graph step.
	MaxStepVisits = 100
	// MaxActivityAttempts bounds the configured Temporal retry count for an activity.
	MaxActivityAttempts = 10
	// DefaultActivityTimeout bounds an activity attempt when workflow policy omits its timeout.
	DefaultActivityTimeout = "15m"
	// DefaultScheduleTimeout bounds queueing and retries when workflow policy omits the total timeout.
	DefaultScheduleTimeout = "45m"
	// DefaultActivityAttempts sets the retry count when workflow policy omits it.
	DefaultActivityAttempts = 2
	// DefaultStepVisits sets the visit limit when workflow policy omits it.
	DefaultStepVisits = 1
)
