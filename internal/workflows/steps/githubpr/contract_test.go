package githubpr

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestPRContractRejectsInvalidCandidateBeforeActivity(t *testing.T) {
	fields := map[string]json.RawMessage{"candidate": json.RawMessage(`{"repository":"https://github.com/a/b.git","commit":"not-an-exact-sha","working_branch":"feat/topic"}`), "base_branch": json.RawMessage(`"main"`), "title": json.RawMessage(`"Task"`), "body": json.RawMessage(`"Summary"`)}
	if _, err := Descriptor().DecodeInput(steps.Invocation{}, fields); err == nil {
		t.Fatal("invalid candidate accepted")
	}
}
