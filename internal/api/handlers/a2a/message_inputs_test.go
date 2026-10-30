package a2a

import (
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
)

func TestA2AInputsWithoutText(t *testing.T) {
	message := a2a.NewMessage(a2a.MessageRoleUser)
	message.ID = "inputs-only"
	job, err := executionFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": configuredInputs()}}})
	if err != nil {
		t.Fatal(err)
	}
	if job.Inputs["task_title"] != "fix" {
		t.Fatal(job)
	}
}

func configuredInputs() map[string]string { return map[string]string{"task_title": "fix"} }
