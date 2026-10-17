package definition

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"example.com/software-factory/internal/contracts"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

func validate(d contracts.Definition) error {
	if d.SchemaVersion != 1 || !namePattern.MatchString(d.Name) {
		return fmt.Errorf("invalid workflow schema version or name")
	}
	if len(d.Steps) == 0 || len(d.Steps) > 100 {
		return fmt.Errorf("workflow needs 1–100 steps")
	}
	if len(d.Outcomes) == 0 {
		return fmt.Errorf("workflow needs terminal outcomes")
	}
	seen := map[string]bool{}
	for _, o := range d.Outcomes {
		if !namePattern.MatchString(o) || seen["end:"+o] {
			return fmt.Errorf("invalid or duplicate outcome %q", o)
		}
		seen["end:"+o] = true
	}
	for _, s := range d.Steps {
		if !namePattern.MatchString(s.ID) || seen[s.ID] {
			return fmt.Errorf("invalid or duplicate step %q", s.ID)
		}
		seen[s.ID] = true
	}
	if !seen[d.Start] || strings.HasPrefix(d.Start, "end:") {
		return fmt.Errorf("unknown starting step %q", d.Start)
	}
	for _, s := range d.Steps {
		if s.Operation == "" || s.Worker == "" {
			return fmt.Errorf("step %s needs operation and worker", s.ID)
		}
		if (s.Operation == "agent.run") != (s.Persona != "") {
			return fmt.Errorf("step %s: persona is required only for agent.run", s.ID)
		}
		p := Policy(d.Defaults, s.StepPolicy)
		if p.Attempts < 1 || p.Attempts > 10 || p.MaxVisits < 1 || p.MaxVisits > 100 {
			return fmt.Errorf("step %s: invalid attempts or visits", s.ID)
		}
		timeout, e1 := time.ParseDuration(p.Timeout)
		schedule, e2 := time.ParseDuration(p.ScheduleTimeout)
		if e1 != nil || e2 != nil || timeout <= 0 || schedule < timeout {
			return fmt.Errorf("step %s: invalid timeouts", s.ID)
		}
		if !strings.HasPrefix(p.OnLimit, "end:") || !seen[p.OnLimit] {
			return fmt.Errorf("step %s: invalid limit outcome", s.ID)
		}
		if len(s.Routes) == 0 {
			return fmt.Errorf("step %s needs routes", s.ID)
		}
		for _, target := range s.Routes {
			if !seen[target] {
				return fmt.Errorf("step %s: unknown route %q", s.ID, target)
			}
		}
		if s.Poll != nil {
			interval, err := time.ParseDuration(s.Poll.Interval)
			if err != nil || interval <= 0 {
				return fmt.Errorf("step %s: invalid poll interval", s.ID)
			}
			deadline, err := time.ParseDuration(s.Poll.Timeout)
			if err != nil || deadline <= 0 || s.Poll.Outcome != "pending" {
				return fmt.Errorf("step %s: invalid poll policy", s.ID)
			}
			if _, ok := s.Routes[s.Poll.Outcome]; ok {
				return fmt.Errorf("step %s: pending outcome cannot also route", s.ID)
			}
		}
	}
	return nil
}

// Policy merges nonzero overrides with the documented defaults.
func Policy(defaults, overrides contracts.StepPolicy) contracts.StepPolicy {
	p := contracts.StepPolicy{Timeout: "15m", ScheduleTimeout: "45m", Attempts: 2, MaxVisits: 1, OnLimit: "end:changes_requested"}
	for _, v := range []contracts.StepPolicy{defaults, overrides} {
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

func contains(values []string, value string) bool { return slices.Contains(values, value) }
