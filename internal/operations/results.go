package operations

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// DecodeResult enforces size, field, and outcome contracts before an activity’s
// output can control routing. A missing or unexpected export is an error.
func DecodeResult(step contracts.Step, raw json.RawMessage) (contracts.StepResult, error) {
	c, err := contracts.DescribeOperation(step)
	if err != nil {
		return contracts.StepResult{}, err
	}
	return decodeResult(c, raw)
}

// DecodeActivityResult checks the agent's answer before publication. Candidate
// and branch exports are supplied by the fixed commit/push completion sequence.
func DecodeActivityResult(step contracts.Step, raw json.RawMessage) (contracts.StepResult, error) {
	c, err := contracts.DescribeOperation(step)
	if err != nil {
		return contracts.StepResult{}, err
	}
	if c.Activity == contracts.ImplementActivity || c.Activity == contracts.AgentReviewActivity {
		delete(c.Outputs, contracts.FieldCandidate)
		delete(c.Outputs, contracts.FieldWorkingBranch)
	}
	return decodeResult(c, raw)
}

func decodeResult(c contracts.OperationContract, raw json.RawMessage) (contracts.StepResult, error) {
	result := contracts.StepResult{Exports: map[string]json.RawMessage{}}
	if len(raw) > contracts.OperationResultLimit {
		return result, fmt.Errorf("activity result exceeds 64 KiB")
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(raw, &response); err != nil {
		return result, err
	}
	if err := json.Unmarshal(response[contracts.FieldOutcome], &result.Outcome); err != nil {
		return result, err
	}
	if !slices.Contains(c.Outcomes, result.Outcome) {
		return result, fmt.Errorf("unexpected outcome %q", result.Outcome)
	}
	for key, value := range response {
		if key == contracts.FieldOutcome {
			continue
		}
		kind, ok := c.Outputs[key]
		if !ok {
			return result, fmt.Errorf("unexpected result field %s", key)
		}
		if err := contracts.ValidateOperationValue(kind, value); err != nil {
			return result, err
		}
		result.Exports[key] = value
	}
	for key := range c.Outputs {
		if _, ok := result.Exports[key]; !ok {
			return result, fmt.Errorf("missing result field %s", key)
		}
	}
	if result.Outcome == contracts.ReviewOutcomeChangesRequested {
		var feedback string
		_ = json.Unmarshal(result.Exports[contracts.FieldFeedback], &feedback)
		if strings.TrimSpace(feedback) == "" {
			return result, fmt.Errorf("rejection needs actionable feedback")
		}
	}
	return result, nil
}
