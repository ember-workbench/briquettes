package agent

import (
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestPromptWithOptionalInlineInstructions(t *testing.T) {
	for _, inline := range []string{"", "Step-only guidance"} {
		prompt := BuildPrompt(contracts.AgentContext{Instructions: inline, Task: "Requested task"}, contracts.InvocationContext{
			InstructionFiles: []contracts.InstructionFile{{Path: "IMPLEMENT.md", Content: "Project-only guidance"}},
		})
		require.Contains(t, prompt, ".midnight/instructions/IMPLEMENT.md")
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
