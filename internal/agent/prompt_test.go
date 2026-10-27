package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPromptWithOptionalInlineInstructions(t *testing.T) {
	for _, inline := range []string{"", "Step-only guidance"} {
		prompt := BuildPrompt(AgentContext{Instructions: inline, TaskTitle: "Requested task"}, InvocationContext{
			InstructionFiles: []InstructionFile{{Path: ".midnight/workflows/software-change/IMPLEMENT.md", Content: "Project-only guidance"}},
		})
		require.Contains(t, prompt, ".midnight/workflows/software-change/IMPLEMENT.md")
		require.Contains(t, prompt, "Project-only guidance")
		require.Contains(t, prompt, "Requested task")
		if inline == "" {
			require.NotContains(t, prompt, "Step instructions:")
		} else {
			require.Contains(t, prompt, "Step instructions:\nStep-only guidance")
			require.Less(t, strings.Index(prompt, "Project-only guidance"), strings.Index(prompt, "Step-only guidance"))
		}
	}
}

func TestBuildPromptTaskDetails(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		for _, description := range []string{"", "  ", "First line\n第二行"} {
			prompt := BuildPrompt(AgentContext{TaskTitle: "Fix login", TaskDescription: description}, InvocationContext{ResultContract: contract})
			require.Contains(t, prompt, "Task title:\nFix login")
			if strings.TrimSpace(description) == "" {
				require.NotContains(t, prompt, "Task description:")
			} else {
				require.Contains(t, prompt, "Task description:\nFirst line\n第二行")
			}
		}
	}
}

func TestPromptIndependentOfOrchestrationAttempts(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		t.Run(contract, func(t *testing.T) {
			input := AgentContext{TaskTitle: "Fix login", Feedback: "Handle expired sessions"}
			runtime := InvocationContext{Workspace: "/workspace", Notes: "/workspace/notes.md", ResultContract: contract, Visit: 1, Attempt: 1}
			first := BuildPrompt(input, runtime)
			runtime.Visit = 3
			runtime.Attempt = 2
			require.Equal(t, first, BuildPrompt(input, runtime), "orchestration counters must not affect task instructions")
			require.Contains(t, first, "/workspace")
			require.Contains(t, first, "/workspace/notes.md")
			require.Contains(t, first, "Handle expired sessions")
		})
	}
}

func TestPromptExplainsPreparedGitContext(t *testing.T) {
	for _, contract := range []string{"implementation", "review"} {
		t.Run(contract, func(t *testing.T) {
			prompt := BuildPrompt(AgentContext{Instructions: "Follow AGENTS.md."}, InvocationContext{ResultContract: contract})
			require.Contains(t, prompt, "Work on the current branch in the supplied workspace.")
			require.Contains(t, prompt, "Do not create or switch branches or worktrees, or reset, rebase, or merge the checkout.")
			require.Contains(t, prompt, "Leave your changes uncommitted. Do not commit, push, or open pull requests.")
			require.Contains(t, prompt, "These Git instructions take precedence over repository guidance about starting new work; follow the remaining repository guidance.")
			require.NotContains(t, prompt, "worker")
			require.NotContains(t, prompt, "factory")
			require.NotContains(t, prompt, "workflow")
			require.Contains(t, prompt, "Follow AGENTS.md.")
		})
	}
	prompt := BuildPrompt(AgentContext{}, InvocationContext{ResultContract: "report"})
	require.NotContains(t, prompt, "Work on the current branch")
}
