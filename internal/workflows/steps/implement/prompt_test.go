package implement

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPromptTaskDetails(t *testing.T) {
	for _, description := range []string{"", "  ", "First line\n第二行"} {
		input := Input{TaskTitle: "Fix login", TaskDescription: description, IssueURL: "https://example.com/issue/1"}
		prompt := BuildPrompt(input, "/workspace", "/workspace/notes")
		require.Contains(t, prompt, "Task title:\nFix login")
		require.Contains(t, prompt, "https://example.com/issue/1")
		if strings.TrimSpace(description) == "" {
			require.NotContains(t, prompt, "Task description:")
		} else {
			require.Contains(t, prompt, "Task description:\nFirst line\n第二行")
		}
	}
}
func TestPromptWithOptionalInlineInstructions(t *testing.T) {
	for _, instructions := range []string{"", "Step-only guidance"} {
		prompt := BuildPrompt(Input{TaskTitle: "Requested task", Instructions: instructions}, "", "")
		require.Contains(t, prompt, "Requested task")
		if instructions == "" {
			require.NotContains(t, prompt, "Step instructions:")
		} else {
			require.Contains(t, prompt, "Step instructions:\nStep-only guidance")
		}
	}
}
func TestPromptIndependentOfOrchestrationAttempts(t *testing.T) {
	input := Input{TaskTitle: "Fix login", Feedback: "Handle expired sessions",
		Visit: 1}
	first := BuildPrompt(input, "/workspace", "/workspace/notes.md")
	input.Visit = 3
	input.WorkerRevision = "2"
	require.Equal(t, first, BuildPrompt(input, "/workspace", "/workspace/notes.md"))
	require.Contains(t, first, "/workspace")
	require.Contains(t, first, "/workspace/notes.md")
	require.Contains(t, first, "Handle expired sessions")
}
func TestPromptExplainsPreparedGitContext(t *testing.T) {
	prompt := BuildPrompt(Input{Instructions: "Follow AGENTS.md."}, "", "")
	for _, text := range []string{"Work on the current branch in the supplied workspace.", "Do not create or switch branches or worktrees, or reset, rebase, or merge the checkout.", "Leave your changes uncommitted. Do not commit, push, or open pull requests.", "These Git instructions take precedence over repository guidance about starting new work; follow the remaining repository guidance.", "Follow AGENTS.md."} {
		require.Contains(t, prompt, text)
	}
	for _, text := range []string{"worker", "factory", "workflow"} {
		require.NotContains(t, prompt, text)
	}
}
