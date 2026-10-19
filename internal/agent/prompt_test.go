package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPromptWithOptionalInlineInstructions(t *testing.T) {
	for _, inline := range []string{"", "Step-only guidance"} {
		prompt := BuildPrompt(AgentContext{Instructions: inline, Task: "Requested task"}, InvocationContext{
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
