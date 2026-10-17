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
	result := contracts.StepResult{Exports: map[string]json.RawMessage{}}
	if len(raw) > 64*1024 {
		return result, fmt.Errorf("activity result exceeds 64 KiB")
	}
	c, err := Describe(step)
	if err != nil {
		return result, err
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(raw, &response); err != nil {
		return result, err
	}
	if err := json.Unmarshal(response["outcome"], &result.Outcome); err != nil {
		return result, err
	}
	if !slices.Contains(c.Outcomes, result.Outcome) {
		return result, fmt.Errorf("unexpected outcome %q", result.Outcome)
	}
	for key, value := range response {
		if key == "outcome" {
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
	if result.Outcome == "changes_requested" {
		var feedback string
		_ = json.Unmarshal(result.Exports["feedback"], &feedback)
		if strings.TrimSpace(feedback) == "" {
			return result, fmt.Errorf("rejection needs actionable feedback")
		}
	}
	return result, nil
}
