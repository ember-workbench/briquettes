package operations_test

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func TestAgentInstructionFilesBinding(t *testing.T) {
	for _, kind := range []string{"implementation", "review", "report"} {
		t.Run(kind, func(t *testing.T) {
			step := definition.Step{Worker: "worker", Operation: "agent.run", With: map[string]operations.Binding{
				"result_contract": literal(kind), "instructions": literal("step guidance"), "task_title": literal("task_title"),
				"instruction_files": literal([]string{"team-guide.txt", "docs/role-guidance.md"}),
			}}
			_, input, err := operations.BuildInput(step.Operation, step.With, execution.Invocation{}, operations.BindingState{Workflow: "software-change"})
			require.NoError(t, err)
			encoded, err := json.Marshal(input)
			require.NoError(t, err)
			var decoded struct {
				InstructionFiles []string `json:"instruction_files"`
			}
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, []string{".midnight/workflows/software-change/team-guide.txt", ".midnight/workflows/software-change/docs/role-guidance.md"}, decoded.InstructionFiles)
		})
	}
}

func TestInstructionFilesRejectInvalidBindings(t *testing.T) {
	for _, files := range []any{"WORKFLOW.md", []int{1}, []string{""}, []string{"../outside.md"}, []string{"/tmp/outside.md"}, []string{"docs/../outside.md"}, []string{"docs\\guide.md"}, []string{"."}} {
		step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{
			"result_contract": literal("report"), "instructions": literal("instructions"), "task_title": literal("task_title"), "instruction_files": literal(files),
		}}
		_, _, err := operations.BuildInput(step.Operation, step.With, execution.Invocation{}, operations.BindingState{})
		require.Error(t, err, "invalid instruction_files: %v", files)
	}
}
