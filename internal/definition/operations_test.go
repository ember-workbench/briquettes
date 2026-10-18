package definition

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func literal(v any) contracts.Binding { b, _ := json.Marshal(v); return contracts.Binding{Value: b} }
func TestCodeInputsDeclareGitSource(t *testing.T) {
	workers := map[string]contracts.WorkerDescriptor{"coder": {WorkspaceOwner: "coder", Operations: []string{"agent.run"}}}
	step := contracts.Step{ID: "implement", Operation: "agent.run", Worker: "coder", With: map[string]contracts.Binding{"result_contract": literal("implementation"), "task": literal("work"), "repository": literal("https://github.com/a/b.git"), "base_branch": literal("main"), "working_branch": literal("feature")}, Routes: map[string]string{"completed": "end:done"}}
	require.NoError(t, validateOperationStep(step, workers))
	step.With["candidate"] = literal(contracts.CandidateRef{Commit: "exact"})
	require.NoError(t, validateOperationStep(step, workers))
	step.With["checkout"] = literal(contracts.WorkspaceID{})
	require.Error(t, validateOperationStep(step, workers))
	delete(step.With, "checkout")
	for _, field := range []string{"repository", "base_branch", "working_branch"} {
		saved := step.With[field]
		delete(step.With, field)
		require.Error(t, validateOperationStep(step, workers))
		step.With[field] = saved
	}
	step.With = map[string]contracts.Binding{"result_contract": literal("review"), "task": literal("review"), "candidate": literal(contracts.CandidateRef{Commit: "exact"})}
	step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
	require.NoError(t, validateOperationStep(step, workers))
	delete(step.With, "candidate")
	require.Error(t, validateOperationStep(step, workers))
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
				require.NoError(t, validateOperationStep(step, workers))

			})
		}
	}
}

func TestCIRejectsRemovedSelectionFields(t *testing.T) {
	workers := map[string]contracts.WorkerDescriptor{"github": {Operations: []string{"github.ci.inspect"}}}
	step := contracts.Step{Worker: "github", Operation: "github.ci.inspect", With: map[string]contracts.Binding{"candidate": literal(contracts.CandidateRef{})}, Routes: map[string]string{"passed": "end:done", "failed": "end:done", "pending": "end:done"}}
	require.NoError(t, validateOperationStep(step, workers))
	for k, v := range map[string]any{"workflow": "ci.yml", "event": "push", "required_jobs": []string{"test"}} {
		step.With[k] = literal(v)
		require.Error(t, validateOperationStep(step, workers))
		delete(step.With, k)
	}
}
