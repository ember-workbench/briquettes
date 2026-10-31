package catalog

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func literal(v any) stepcontract.Binding {
	b, _ := json.Marshal(v)
	return stepcontract.Binding{Value: b}
}
func TestCodeInputsDeclareGitSource(t *testing.T) {
	workers := map[string]definition.WorkerDescriptor{"coder": {WorkspaceGroup: "coder", Operations: []string{"agent.implement", "agent.review", "agent.report"}}}
	step := definition.Step{ID: "implement", Type: "agent.implement", Agent: "implementer", Workspace: "files", Worker: "coder", With: map[string]stepcontract.Binding{"task_title": literal("work"), "repository": literal("https://github.com/a/b.git"), "base_branch": literal("main"), "working_branch": literal("feature")}, Routes: map[string]string{"completed": "end:done"}}
	require.NoError(t, definition.ValidateStep(step, workers, testRegistry(t)))
	step.With["candidate"] = literal(codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"})
	require.NoError(t, definition.ValidateStep(step, workers, testRegistry(t)))
	step.With["checkout"] = literal(workspace.ID{})
	require.Error(t, definition.ValidateStep(step, workers, testRegistry(t)))
	delete(step.With, "checkout")
	for _, field := range []string{"repository", "base_branch", "working_branch"} {
		saved := step.With[field]
		delete(step.With, field)
		require.Error(t, definition.ValidateStep(step, workers, testRegistry(t)))
		step.With[field] = saved
	}
	step.Type = "agent.review"
	step.With = map[string]stepcontract.Binding{"task_title": literal("review"), "candidate": literal(codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"})}
	step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
	require.NoError(t, definition.ValidateStep(step, workers, testRegistry(t)))
	delete(step.With, "candidate")
	require.Error(t, definition.ValidateStep(step, workers, testRegistry(t)))
}

func TestAgentInstructionsAreOptional(t *testing.T) {
	for _, kind := range []string{"agent.implement", "agent.review", "agent.report"} {
		for _, inline := range []string{"", "Follow project guidance"} {
			t.Run(kind+fmt.Sprint(inline), func(t *testing.T) {
				step := definition.Step{Worker: "worker", Type: kind, Agent: "test-agent", Workspace: "files", With: map[string]stepcontract.Binding{
					"task_title": literal("task_title"),
				}, Routes: map[string]string{"completed": "end:done"}}
				if kind != "agent.report" {
					if kind == "agent.implement" {
						step.With["repository"] = literal("https://github.com/a/b.git")
						step.With["base_branch"] = literal("main")
						step.With["working_branch"] = literal("feature")
					}
				}
				if kind == "agent.review" {
					step.With["candidate"] = literal(codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"})
					step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
				}
				if inline != "" {
					step.With["instructions"] = literal(inline)
				}
				workers := map[string]definition.WorkerDescriptor{"worker": {WorkspaceGroup: "files", Operations: []string{"agent.implement", "agent.review", "agent.report"}}}
				require.NoError(t, definition.ValidateStep(step, workers, testRegistry(t)))

			})
		}
	}
}

func TestCIRejectsRemovedSelectionFields(t *testing.T) {
	workers := map[string]definition.WorkerDescriptor{"github": {Operations: []string{"github.ci.inspect"}}}
	step := definition.Step{Worker: "github", Type: "github.ci.inspect", With: map[string]stepcontract.Binding{"candidate": literal(codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"})}, Routes: map[string]string{"passed": "end:done", "failed": "end:done", "pending": "end:done"}}
	require.NoError(t, definition.ValidateStep(step, workers, testRegistry(t)))
	for k, v := range map[string]any{"workflow": "ci.yml", "event": "push", "required_jobs": []string{"test"}} {
		step.With[k] = literal(v)
		require.Error(t, definition.ValidateStep(step, workers, testRegistry(t)))
		delete(step.With, k)
	}
}
