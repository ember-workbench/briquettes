package definition

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	maxDefinitionNameLength = 80
	maxWorkflowSteps        = 100
	// MaxDescriptionLength bounds informational descriptions in Unicode code points.
	MaxDescriptionLength = 4096
)

var namePattern = regexp.MustCompile(fmt.Sprintf(`^[A-Za-z0-9_-]{1,%d}$`, maxDefinitionNameLength))

func validate(d Definition) error {
	if utf8.RuneCountInString(d.Description) > MaxDescriptionLength {
		return fmt.Errorf("workflow description exceeds %d characters", MaxDescriptionLength)
	}
	for key, input := range d.Inputs {
		if utf8.RuneCountInString(input.Description) > MaxDescriptionLength {
			return fmt.Errorf("input %s description exceeds %d characters", key, MaxDescriptionLength)
		}
	}
	if d.SchemaVersion != WorkflowSchemaVersion || !namePattern.MatchString(d.Name) {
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
		if !namePattern.MatchString(o) || seen[TerminalRoutePrefix+o] {
			return fmt.Errorf("invalid or duplicate outcome %q", o)
		}
		seen[TerminalRoutePrefix+o] = true
	}
	for _, s := range d.Steps {
		if !namePattern.MatchString(s.ID) || strings.HasPrefix(s.ID, workspace.InternalStepPrefix) || seen[s.ID] {
			return fmt.Errorf("invalid or duplicate step %q", s.ID)
		}
		seen[s.ID] = true
	}
	if !seen[d.Start] || strings.HasPrefix(d.Start, TerminalRoutePrefix) {
		return fmt.Errorf("unknown starting step %q", d.Start)
	}
	for _, s := range d.Steps {
		if s.Operation == "" || s.Worker == "" {
			return fmt.Errorf("step %s needs operation and worker", s.ID)
		}
		p := EffectivePolicy(d.Defaults, s.StepPolicy)
		if p.Attempts < 1 || p.Attempts > MaxActivityAttempts || p.MaxVisits < 1 || p.MaxVisits > MaxStepVisits {
			return fmt.Errorf("step %s: invalid attempts or visits", s.ID)
		}
		timeout, e1 := time.ParseDuration(p.Timeout)
		schedule, e2 := time.ParseDuration(p.ScheduleTimeout)
		if e1 != nil || e2 != nil || timeout <= 0 || schedule < timeout {
			return fmt.Errorf("step %s: invalid timeouts", s.ID)
		}
		if !strings.HasPrefix(p.OnLimit, TerminalRoutePrefix) || !seen[p.OnLimit] {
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
			if err != nil || deadline <= 0 || s.Poll.Outcome != githubci.OutcomePending {
				return fmt.Errorf("step %s: invalid poll policy", s.ID)
			}
			if _, ok := s.Routes[s.Poll.Outcome]; ok {
				return fmt.Errorf("step %s: pending outcome cannot also route", s.ID)
			}
		}
	}
	return nil
}
