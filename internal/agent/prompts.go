package agent

import (
	"fmt"

	"example.com/software-factory/internal/factory"
)

// Prompts are application policy. The harness supplies tools; Temporal neither
// interprets these instructions nor decides whether generated code is correct.
func coderPrompt(input factory.CodeInput) string {
	return fmt.Sprintf(`You are the coder in a local software factory.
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

func reviewerPrompt(input factory.ReviewInput, checkOutput string) string {
	return fmt.Sprintf(`You are an independent reviewer. Do not modify files.
Read the implementation and compare it with the requirements.
Return JSON containing boolean approved and actionable string feedback.
Reject incomplete or incorrect work.

Task:
%s

Base commit: %s
Candidate commit: %s

Acceptance check output:
%s
`, input.Job.Task, input.Candidate.BaseCommit, input.Candidate.Commit, checkOutput)
}
