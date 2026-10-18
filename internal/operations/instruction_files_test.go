package operations

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestAgentInstructionFilesBinding(t *testing.T) {
	for _, kind := range []string{"implementation", "review", "report"} {
		t.Run(kind, func(t *testing.T) {
			step := contracts.Step{Worker: "worker", Persona: "persona", Operation: "agent.run", With: map[string]contracts.Binding{
				"result_contract": literal(kind), "instructions": literal("step guidance"), "task": literal("task"),
				"instruction_files": literal([]string{"team-guide.txt", "docs/role-guidance.md"}),
			}}
			_, input, err := BuildInput(step, contracts.Invocation{}, contracts.BindingState{})
			require.NoError(t, err)
			encoded, err := json.Marshal(input)
			require.NoError(t, err)
			var decoded struct {
				InstructionFiles []string `json:"instruction_files"`
			}
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, []string{"team-guide.txt", "docs/role-guidance.md"}, decoded.InstructionFiles)
		})
	}
}

func TestInstructionFilesRejectInvalidBindings(t *testing.T) {
	for _, files := range []any{"WORKFLOW.md", []int{1}, []string{""}, []string{"../outside.md"}, []string{"/tmp/outside.md"}, []string{"docs/../outside.md"}, []string{"docs\\guide.md"}, []string{"."}} {
		step := contracts.Step{Operation: "agent.run", With: map[string]contracts.Binding{
			"result_contract": literal("report"), "instructions": literal("instructions"), "task": literal("task"), "instruction_files": literal(files),
		}}
		_, _, err := BuildInput(step, contracts.Invocation{}, contracts.BindingState{})
		require.Error(t, err, "invalid instruction_files: %v", files)
	}
}
