package review

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

//go:embed response.json
var schema string

// ResponseSchema returns the JSON response schema required by the review agent.
func ResponseSchema() []byte { return []byte(schema) }

// BuildPrompt assembles the complete step-owned instructions and supplied work context.
func BuildPrompt(input Input, workspace, notes string) string {
	var b strings.Builder
	fmt.Fprint(&b, "Response format:\n")
	fmt.Fprint(&b, "Return the review decision as code=\"approved\" or code=\"changes_requested\". Put requested corrections in feedback and the assessment in summary.\n")
	fmt.Fprintf(&b, "Include a single-line Conventional Commit commit_title (at most %d UTF-8 bytes), including when no edits are needed.\n\nGit context:\nThe checkout and working branch are already prepared for this task. Work on the current branch in the supplied workspace.\nDo not create or switch branches or worktrees, or reset, rebase, or merge the checkout.\nLeave your changes uncommitted. Do not commit, push, or open pull requests.\nThese Git instructions take precedence over repository guidance about starting new work; follow the remaining repository guidance.\n\n", codevisit.CommitTitleLimit)
	writeTask(&b, input)
	if input.Candidate != nil {
		data, _ := json.Marshal(input.Candidate)
		fmt.Fprintf(&b, "\nCandidate metadata:\n%s\n", data)
	}
	if input.Checks != nil {
		data, _ := json.Marshal(input.Checks)
		fmt.Fprintf(&b, "\nCheck results:\n%s\n", data)
	}
	fmt.Fprintf(&b, "\nWorkspace: %s\n", workspace)
	if notes != "" {
		fmt.Fprintf(&b, "\nTask notes directory: %s\n", notes)
	}
	fmt.Fprint(&b, "\nResponse contract: review. Return only the requested structured JSON.\n")
	return b.String()
}

func writeTask(w io.Writer, t Input) {
	if strings.TrimSpace(t.Instructions) != "" {
		_, _ = fmt.Fprintf(w, "Step instructions:\n%s\n\n", t.Instructions) // Writing to a strings.Builder cannot fail.
	}
	_, _ = fmt.Fprintf(w, "Task title:\n%s\n", t.TaskTitle) // Writing to a strings.Builder cannot fail.
	if strings.TrimSpace(t.TaskDescription) != "" {
		_, _ = fmt.Fprintf(w, "\nTask description:\n%s\n", t.TaskDescription) // Writing to a strings.Builder cannot fail.
	}
	if t.IssueURL != "" {
		_, _ = fmt.Fprintf(w, "\nIssue reference:\n%s\n", t.IssueURL) // Writing to a strings.Builder cannot fail.
	}
}
