package definition

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

const (
	maxDefinitionNameLength = 80
	maxWorkflowSteps        = 100
)

var namePattern = regexp.MustCompile(fmt.Sprintf(`^[A-Za-z0-9_-]{1,%d}$`, maxDefinitionNameLength))

func validate(d contracts.Definition) error {
	if d.SchemaVersion != contracts.WorkflowSchemaVersion || !namePattern.MatchString(d.Name) {
		return fmt.Errorf("invalid workflow schema version or name")
	}
	if len(d.Steps) == 0 || len(d.Steps) > maxWorkflowSteps {
		return fmt.Errorf("workflow needs 1–%d steps", maxWorkflowSteps)
	}
	if len(d.Outcomes) == 0 {
		return fmt.Errorf("workflow needs terminal outcomes")
	}
	seen := map[string]bool{}
	for _, o := range d.Outcomes {
		if !namePattern.MatchString(o) || seen[contracts.TerminalRoutePrefix+o] {
			return fmt.Errorf("invalid or duplicate outcome %q", o)
		}
		seen[contracts.TerminalRoutePrefix+o] = true
	}
	for _, s := range d.Steps {
		if !namePattern.MatchString(s.ID) || strings.HasPrefix(s.ID, contracts.InternalStepPrefix) || seen[s.ID] {
			return fmt.Errorf("invalid or duplicate step %q", s.ID)
		}
		seen[s.ID] = true
	}
	if !seen[d.Start] || strings.HasPrefix(d.Start, contracts.TerminalRoutePrefix) {
		return fmt.Errorf("unknown starting step %q", d.Start)
	}
	for _, s := range d.Steps {
		if s.Operation == "" || s.Worker == "" {
			return fmt.Errorf("step %s needs operation and worker", s.ID)
		}
		p := contracts.EffectivePolicy(d.Defaults, s.StepPolicy)
		if p.Attempts < 1 || p.Attempts > contracts.MaxActivityAttempts || p.MaxVisits < 1 || p.MaxVisits > contracts.MaxStepVisits {
			return fmt.Errorf("step %s: invalid attempts or visits", s.ID)
		}
		timeout, e1 := time.ParseDuration(p.Timeout)
		schedule, e2 := time.ParseDuration(p.ScheduleTimeout)
		if e1 != nil || e2 != nil || timeout <= 0 || schedule < timeout {
			return fmt.Errorf("step %s: invalid timeouts", s.ID)
		}
		if !strings.HasPrefix(p.OnLimit, contracts.TerminalRoutePrefix) || !seen[p.OnLimit] {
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
			if err != nil || deadline <= 0 || s.Poll.Outcome != contracts.CIOutcomePending {
				return fmt.Errorf("step %s: invalid poll policy", s.ID)
			}
			if _, ok := s.Routes[s.Poll.Outcome]; ok {
				return fmt.Errorf("step %s: pending outcome cannot also route", s.ID)
			}
		}
	}
	return nil
}
