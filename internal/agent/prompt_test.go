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
