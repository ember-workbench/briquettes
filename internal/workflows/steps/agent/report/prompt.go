package report

import (
	_ "embed"
	"fmt"
	"io"
	"strings"
)

//go:embed response.json
var schema string

// ResponseSchema returns the JSON response schema required by the report publication agent.
func ResponseSchema() []byte { return []byte(schema) }

// BuildPrompt assembles the complete step-owned instructions and supplied work context.
func BuildPrompt(input Input, workspace, notes string) string {
	var b strings.Builder
	fmt.Fprint(&b, "Response format:\n")
	fmt.Fprint(&b, "Return code=\"completed\" with a nonblank summary of the result.\n")
	fmt.Fprint(&b, "Put the nonblank report content in report.\n\n")
	writeTask(&b, input)
	if input.Feedback != "" {
		fmt.Fprintf(&b, "\nFeedback:\n%s\n", input.Feedback)
	}
	fmt.Fprintf(&b, "\nWorkspace: %s\n", workspace)
	if notes != "" {
		fmt.Fprintf(&b, "\nTask notes directory: %s\n", notes)
	}
	fmt.Fprint(&b, "\nResponse contract: report. Return only the requested structured JSON.\n")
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
