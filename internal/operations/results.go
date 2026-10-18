package operations

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
)

// CompleteCodeResult exports a published candidate and validates the whole
// operation result before the configured graph can route on it.
func CompleteCodeResult(c Contract, answer execution.StepResult, candidate gitops.CandidateRef) (execution.StepResult, error) {
	fields := maps.Clone(answer.Exports)
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	fields[FieldCandidate], _ = json.Marshal(candidate)
	fields[FieldWorkingBranch], _ = json.Marshal(candidate.WorkingBranch)
	fields[FieldOutcome], _ = json.Marshal(answer.Outcome)
	raw, err := json.Marshal(fields)
	if err != nil {
		return execution.StepResult{}, err
	}
	return DecodeResult(c, raw)
}

// DecodeResult enforces size, field, and outcome contracts before an activity’s
// output can control routing. A missing or unexpected export is an error.
func DecodeResult(c Contract, raw json.RawMessage) (execution.StepResult, error) {
	return decodeResult(c, raw)
}

// DecodeActivityResult checks the agent's answer before publication. Candidate
// and branch exports are supplied by the fixed commit/push completion sequence.
func DecodeActivityResult(c Contract, raw json.RawMessage) (execution.StepResult, error) {
	c.Outputs = c.ActivityOutputs
	return decodeResult(c, raw)
}

func decodeResult(c Contract, raw json.RawMessage) (execution.StepResult, error) {
	result := execution.StepResult{Exports: map[string]json.RawMessage{}}
	if len(raw) > execution.StepResultLimit {
		return result, fmt.Errorf("activity result exceeds 64 KiB")
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(raw, &response); err != nil {
		return result, err
	}
	if err := json.Unmarshal(response[FieldOutcome], &result.Outcome); err != nil {
		return result, err
	}
	if !slices.Contains(c.Outcomes, result.Outcome) {
		return result, fmt.Errorf("unexpected outcome %q", result.Outcome)
	}
	for key, value := range response {
		if key == FieldOutcome {
			continue
		}
		kind, ok := c.Outputs[key]
		if !ok {
			return result, fmt.Errorf("unexpected result field %s", key)
		}
		if err := ValidateValue(kind, value); err != nil {
			return result, err
		}
		result.Exports[key] = value
	}
	for key := range c.Outputs {
		if _, ok := result.Exports[key]; !ok {
			return result, fmt.Errorf("missing result field %s", key)
		}
	}
	if result.Outcome == agent.OutcomeChangesRequested {
		var feedback string
		_ = json.Unmarshal(result.Exports[FieldFeedback], &feedback)
		if strings.TrimSpace(feedback) == "" {
			return result, fmt.Errorf("rejection needs actionable feedback")
		}
	}
	return result, nil
}
