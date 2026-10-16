package coder

import (
	"fmt"

	"example.com/software-factory/internal/contracts"
)

// The prompt is service policy; the harness supplies the model/tool loop.
func coderPrompt(input contracts.CodeInput) string {
	return fmt.Sprintf(`You are the coder in a local software contracts.
Implement the task in this repository using the Go standard library only.
Edit project files, not git metadata. Do not commit; the worker captures changes.

Task:
%s

Previous reviewer feedback:
%s

The demo Slugify function must lowercase ASCII letters, preserve ASCII digits,
collapse runs of other characters to one hyphen, and trim hyphens.
`, input.Job.Task, input.Feedback)
}
