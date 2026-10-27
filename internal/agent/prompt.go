package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
)

// BuildPrompt describes the response fields and presents the supplied task inputs.
// Behavioral instructions come from the workflow and its instruction files.
func BuildPrompt(input AgentContext, runtime InvocationContext) string {
	var b strings.Builder
	fmt.Fprint(&b, "Response format:\n")
	if runtime.ResultContract == harness.ResultReview {
		fmt.Fprintf(&b, "Return the review decision as code=%q or code=%q. Put requested corrections in feedback and the assessment in summary.\n", OutcomeApproved, OutcomeChangesRequested)
	} else {
		fmt.Fprintf(&b, "Return code=%q with a nonblank summary of the result.\n", OutcomeCompleted)
	}
	if runtime.ResultContract != harness.ResultReport {
		fmt.Fprintf(&b, "Include a single-line Conventional Commit commit_title (at most %d UTF-8 bytes), including when no edits are needed.\n", gitops.CommitTitleLimit)
	} else {
		fmt.Fprint(&b, "Put the nonblank report content in report.\n")
	}
	fmt.Fprintln(&b)
	for _, file := range runtime.InstructionFiles {
		fmt.Fprintf(&b, "Project instruction file (%s):\n%s\n\n", file.Path, file.Content)
	}
	if strings.TrimSpace(input.Instructions) != "" {
		fmt.Fprintf(&b, "Step instructions:\n%s\n\n", input.Instructions)
	}
	fmt.Fprintf(&b, "Task title:\n%s\n", input.TaskTitle)
	if strings.TrimSpace(input.TaskDescription) != "" {
		fmt.Fprintf(&b, "\nTask description:\n%s\n", input.TaskDescription)
	}
	if input.IssueURL != "" {
		fmt.Fprintf(&b, "\nIssue reference:\n%s\n", input.IssueURL)
	}
	if input.Feedback != "" {
		fmt.Fprintf(&b, "\nFeedback:\n%s\n", input.Feedback)
	}
	if input.Candidate != nil {
		data, _ := json.Marshal(input.Candidate)
		fmt.Fprintf(&b, "\nCandidate metadata:\n%s\n", data)
	}
	if input.Checks != nil {
		data, _ := json.Marshal(input.Checks)
		fmt.Fprintf(&b, "\nCheck results:\n%s\n", data)
	}
	fmt.Fprintf(&b, "\nWorkspace: %s\n", runtime.Workspace)
	if runtime.Notes != "" {
		fmt.Fprintf(&b, "\nTask notes directory: %s\n", runtime.Notes)
	}
	fmt.Fprintf(&b, "\nResponse contract: %s. Return only the requested structured JSON.\n", runtime.ResultContract)
	return b.String()
}
