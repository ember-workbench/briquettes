package reviewer

import (
	"fmt"

	"example.com/software-factory/internal/contracts"
)

// The prompt is service policy; the harness supplies the model/tool loop.
func reviewerPrompt(input contracts.ReviewInput, checkOutput string) string {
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
