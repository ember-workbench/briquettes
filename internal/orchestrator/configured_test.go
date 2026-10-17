package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/definition"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
)

type configuredScenario struct {
	calls                                        []string
	implementations, pushes, polls               int
	rejectCI, rejectReview, pending, pushFailure bool
	neverReady                                   bool
	feedback                                     []string
	checkVisits                                  []int
}

func configuredExecution(t *testing.T) contracts.Execution {
	t.Helper()
	data, err := os.ReadFile("../../docs/superpowers/specs/examples/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := definition.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return contracts.Execution{JobID: "job", Digest: "digest", Definition: d, Inputs: map[string]string{"repository": "https://github.com/a/b.git", "base_branch": "main", "working_branch": "factory/job", "task": "fix"}, Workers: map[string]contracts.WorkerDescriptor{
		"coder": {ID: "coder", Queue: "coder", Revision: "1"}, "reviewer": {ID: "reviewer", Queue: "reviewer", Revision: "1"}, "github": {ID: "github", Queue: "github", Revision: "1"},
	}, Personas: map[string]contracts.PersonaDescriptor{"coder": {ID: "coder", Revision: "1", Instructions: "Implement"}, "reviewer": {ID: "reviewer", Revision: "1", Instructions: "Review"}}}
}

func (s *configuredScenario) register(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PrepareInput) (contracts.PrepareResult, error) {
		s.calls = append(s.calls, "prepare")
		return contracts.PrepareResult{Outcome: "completed", Workspace: contracts.WorkspaceID{JobID: i.JobID, PersonaID: "coder"}, BaseCommit: "base"}, nil
	}, activity.RegisterOptions{Name: "PrepareWorkspaceV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.ImplementationInput) (contracts.ImplementationResult, error) {
		s.calls = append(s.calls, "implement")
		s.implementations++
		s.feedback = append(s.feedback, i.Feedback)
		return contracts.ImplementationResult{Outcome: "completed", Summary: "done", CommitMessage: "fix: task", Checkpoint: contracts.ArtifactRef{ID: "files", Digest: "digest", MediaType: "application/x-tar"}}, nil
	}, activity.RegisterOptions{Name: "ImplementV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CommitInput) (contracts.CommitResult, error) {
		s.calls = append(s.calls, "commit")
		return contracts.CommitResult{Outcome: "completed", Candidate: contracts.CandidateRef{Repository: "https://github.com/a/b.git", Commit: fmt.Sprintf("commit-%d", i.Visit), BaseCommit: "base", WorkingBranch: "factory/job", GitArtifact: contracts.ArtifactRef{ID: "git", Digest: "digest", MediaType: "application/x-git-bundle"}}}, nil
	}, activity.RegisterOptions{Name: "CommitCheckpointV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PushInput) (contracts.PushResult, error) {
		s.calls = append(s.calls, "push")
		s.pushes++
		if s.pushFailure && s.pushes == 1 {
			return contracts.PushResult{}, errors.New("network interrupted")
		}
		return contracts.PushResult{Outcome: "completed", Repository: i.Candidate.Repository, WorkingBranch: i.Candidate.WorkingBranch, Commit: i.Candidate.Commit}, nil
	}, activity.RegisterOptions{Name: "PushCandidateV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CIInput) (contracts.CIResult, error) {
		s.calls = append(s.calls, "checks")
		s.polls++
		s.checkVisits = append(s.checkVisits, i.Visit)
		out := "passed"
		feedback := ""
		if s.neverReady || (s.pending && s.polls < 3) {
			out = "pending"
		}
		if s.rejectCI {
			out = "failed"
			feedback = "CI failed"
		}
		return contracts.CIResult{Outcome: out, Checks: contracts.CICheckReport{Status: out, CandidateCommit: i.Candidate.Commit, Workflow: i.Workflow, Feedback: feedback}, Feedback: feedback}, nil
	}, activity.RegisterOptions{Name: "InspectGitHubCIV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.AgentReviewInput) (contracts.AgentReviewResult, error) {
		s.calls = append(s.calls, "review")
		out, feedback := "approved", "looks good"
		if s.rejectReview {
			out, feedback = "changes_requested", "fix the bug"
		}
		return contracts.AgentReviewResult{Outcome: out, Summary: "reviewed", Feedback: feedback}, nil
	}, activity.RegisterOptions{Name: "ReviewV1"})
}

func runConfigured(t *testing.T, s *configuredScenario) (contracts.ExecutionResult, error) {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	env.ExecuteWorkflow(ConfiguredWorkflow, configuredExecution(t))
	var result contracts.ExecutionResult
	err := env.GetWorkflowError()
	if err == nil {
		err = env.GetWorkflowResult(&result)
	}
	return result, err
}
func TestConfiguredSerialOrder(t *testing.T) {
	s := &configuredScenario{}
	result, err := runConfigured(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "approved" || !reflect.DeepEqual(s.calls, []string{"prepare", "implement", "commit", "push", "checks", "review"}) {
		t.Fatalf("%+v %v", result, s.calls)
	}
}
func TestConfiguredPushRetry(t *testing.T) {
	s := &configuredScenario{pushFailure: true}
	_, err := runConfigured(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if s.implementations != 1 || s.pushes != 2 {
		t.Fatalf("implementations=%d pushes=%d", s.implementations, s.pushes)
	}
}
func TestConfiguredBoundedRevision(t *testing.T) {
	for _, ci := range []bool{false, true} {
		t.Run(fmt.Sprint(ci), func(t *testing.T) {
			s := &configuredScenario{rejectCI: ci, rejectReview: !ci}
			result, err := runConfigured(t, s)
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != "changes_requested" || s.implementations != 3 {
				t.Fatalf("%+v calls=%v", result, s.calls)
			}
			if s.feedback[0] != "" || s.feedback[1] == "" {
				t.Fatal(s.feedback)
			}
		})
	}
}
func TestConfiguredPolling(t *testing.T) {
	s := &configuredScenario{pending: true}
	result, err := runConfigured(t, s)
	if err != nil {
		t.Fatal(err)
	}
	if s.polls != 3 || !reflect.DeepEqual(s.checkVisits, []int{1, 1, 1}) || len(result.History) != 6 {
		t.Fatalf("polls %v history %d", s.checkVisits, len(result.History))
	}
}
func TestConfiguredPollingDeadline(t *testing.T) {
	s := &configuredScenario{neverReady: true}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	e := configuredExecution(t)
	e.Definition.Steps[4].Poll.Timeout = "45s"
	env.SetTestTimeout(10 * time.Second)
	env.ExecuteWorkflow(ConfiguredWorkflow, e)
	if env.GetWorkflowError() == nil {
		t.Fatal("missing CI-wait timeout")
	}
	if s.implementations != 1 || s.polls > 2 {
		t.Fatalf("implementations %d polls %d", s.implementations, s.polls)
	}
}

func TestConfiguredCancelPolling(t *testing.T) {
	s := &configuredScenario{neverReady: true}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 10*time.Second)
	env.ExecuteWorkflow(ConfiguredWorkflow, configuredExecution(t))
	if env.GetWorkflowError() == nil {
		t.Fatal("cancelled workflow completed")
	}
	if s.polls != 1 || s.implementations != 1 {
		t.Fatalf("cancellation scheduled more work: polls=%d implementations=%d", s.polls, s.implementations)
	}
}
