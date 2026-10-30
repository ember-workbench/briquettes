package review

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestReviewContractRequiresCandidateAndActionableFeedback(t *testing.T) {
	d := Descriptor()
	_, err := d.DecodeInput(steps.Invocation{}, map[string]json.RawMessage{"result_contract": json.RawMessage(`"review"`), "task_title": json.RawMessage(`"Review this"`)})
	if err == nil {
		t.Fatal("missing candidate accepted")
	}
	_, err = d.DecodeResult(json.RawMessage(`{"outcome":"changes_requested","summary":"Needs work","feedback":"","commit_title":"fix: review","candidate":{},"working_branch":"feat/topic"}`))
	if err == nil {
		t.Fatal("empty rejection feedback accepted")
	}
}
