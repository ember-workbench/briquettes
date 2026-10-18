package operations

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestAgentInstructionFilesBinding(t *testing.T) {
	for _, kind := range []string{"implementation", "review", "report"} {
		t.Run(kind, func(t *testing.T) {
			step := contracts.Step{Worker: "worker", Operation: "agent.run", With: map[string]contracts.Binding{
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

func TestAgentInstructionsAreOptional(t *testing.T) {
	for _, kind := range []string{"implementation", "review", "report"} {
		for _, fileGuidance := range []bool{false, true} {
			t.Run(kind+fmt.Sprint(fileGuidance), func(t *testing.T) {
				step := contracts.Step{Worker: "worker", Operation: "agent.run", With: map[string]contracts.Binding{
					"result_contract": literal(kind), "task": literal("task"),
				}, Routes: map[string]string{"completed": "end:done"}}
				if kind != "report" {
					if kind == "implementation" {
						step.With["repository"] = literal("https://github.com/a/b.git")
						step.With["base_branch"] = literal("main")
						step.With["working_branch"] = literal("feature")
					}
				}
				if kind == "review" {
					step.With["candidate"] = literal(contracts.CandidateRef{Commit: "candidate"})
					step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
				}
				if fileGuidance {
					step.With["instruction_files"] = literal([]string{"guide.md"})
				}
				workers := map[string]contracts.WorkerDescriptor{"worker": {WorkspaceOwner: "files", Operations: []string{"agent.run"}}}
				require.NoError(t, contracts.ValidateOperationStep(step, workers))
				_, _, err := BuildInput(step, contracts.Invocation{}, contracts.BindingState{Workers: workers})
				require.NoError(t, err)
			})
		}
	}
}
