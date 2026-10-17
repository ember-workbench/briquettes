package contracts

// EffectivePolicy layers step overrides over workflow defaults and built-in
// limits. Configuration validation rejects explicit zero values before this merge.
func EffectivePolicy(defaults, overrides StepPolicy) StepPolicy {
	p := StepPolicy{Timeout: "15m", ScheduleTimeout: "45m", Attempts: 2, MaxVisits: 1, OnLimit: "end:changes_requested"}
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
