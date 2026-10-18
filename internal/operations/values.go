package operations

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// ValidateValue checks a contract field’s JSON shape and rejects unknown fields.
// Semantic checks such as remote candidate identity belong to the owning activity.
func ValidateValue(kind string, raw json.RawMessage) error {
	if string(raw) == "null" {
		return fmt.Errorf("null is not a %s", kind)
	}
	var out any
	switch kind {
	case contracts.ValueKindString:
		out = new(string)
	case contracts.ValueKindInstructionFiles:
		out = new([]string)
	case contracts.ValueKindArtifact:
		out = new(contracts.ArtifactRef)
	case contracts.ValueKindCandidate:
		out = new(contracts.CandidateRef)
	case contracts.ValueKindChecks:
		out = new(contracts.CICheckReport)
	default:
		return fmt.Errorf("unknown field kind %s", kind)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("expected %s: %w", kind, err)
	}
	if kind == contracts.ValueKindInstructionFiles {
		return contracts.ValidateInstructionFiles(*out.(*[]string))
	}
	return nil
}
