package operations

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/gitops"
)

// ValidateValue checks a contract field’s JSON shape and rejects unknown fields.
// Semantic checks such as remote candidate identity belong to the owning activity.
func ValidateValue(kind string, raw json.RawMessage) error {
	if string(raw) == "null" {
		return fmt.Errorf("null is not a %s", kind)
	}
	var out any
	switch kind {
	case ValueKindString:
		out = new(string)
	case ValueKindInstructionFiles:
		out = new([]string)
	case ValueKindArtifact:
		out = new(artifact.Ref)
	case ValueKindCandidate:
		out = new(gitops.CandidateRef)
	case ValueKindChecks:
		out = new(githubci.CheckReport)
	default:
		return fmt.Errorf("unknown field kind %s", kind)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("expected %s: %w", kind, err)
	}
	if kind == ValueKindInstructionFiles {
		return agent.ValidateInstructionFiles(*out.(*[]string))
	}
	return nil
}
