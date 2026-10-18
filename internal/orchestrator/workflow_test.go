package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"encoding/json"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
)

type configuredScenario struct {
	implementationFiles, reviewFiles             [][]string
	calls                                        []string
	implementations, pushes, polls               int
	rejectCI, rejectReview, pending, pushFailure bool
	neverReady                                   bool
	prFailure                                    bool
	codeFailure, reviewFailure                   bool
	codeAttempts, reviewAttempts                 int
	checkoutFailure                              bool
	checkoutAttempts                             int
	prs                                          int
	feedback                                     []string
	checkVisits                                  []int
}

func configuredExecution(t *testing.T) contracts.Execution {
	t.Helper()
	data, err := os.ReadFile("../../config/workflows/software-change.yaml")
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
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CheckoutInput) (contracts.CheckoutResult, error) {
		s.calls = append(s.calls, i.StepID)
		s.checkoutAttempts++
		if s.checkoutFailure && s.checkoutAttempts == 1 {
			return contracts.CheckoutResult{}, errors.New("checkout interrupted")
		}
		return contracts.CheckoutResult{Outcome: "completed", Workspace: contracts.WorkspaceID{JobID: i.JobID, PersonaID: i.WorkerID}, BaseCommit: "base"}, nil
	}, activity.RegisterOptions{Name: "CheckoutV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.ImplementationInput) (contracts.ImplementationResult, error) {
		s.implementationFiles = append(s.implementationFiles, i.InstructionFiles)
		s.calls = append(s.calls, "implement")
		s.codeAttempts++
		if s.codeFailure && s.codeAttempts == 1 {
			return contracts.ImplementationResult{}, errors.New("agent interrupted")
		}
		s.implementations++
		s.feedback = append(s.feedback, i.Feedback)
		return contracts.ImplementationResult{Outcome: "completed", Summary: "done", CommitMessage: "fix: task", Candidate: contracts.CandidateRef{Repository: "https://github.com/a/b.git", Commit: fmt.Sprintf("commit-%d", i.Visit), BaseCommit: "base", WorkingBranch: "factory/job"}}, nil
	}, activity.RegisterOptions{Name: "ImplementV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PushInput) (contracts.PushResult, error) {
		s.calls = append(s.calls, "push")
		s.pushes++
		if s.pushFailure && s.pushes == 1 {
			return contracts.PushResult{}, errors.New("network interrupted")
		}
		return contracts.PushResult{Outcome: "completed", Repository: i.Candidate.Repository, WorkingBranch: i.Candidate.WorkingBranch, Commit: i.Candidate.Commit}, nil
	}, activity.RegisterOptions{Name: "PushCandidateV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PRInput) (contracts.PRResult, error) {
		s.calls = append(s.calls, "pr")
		s.prs++
		if s.prFailure && s.prs == 1 {
			return contracts.PRResult{}, errors.New("PR network error")
		}
		return contracts.PRResult{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: "CreateGitHubPRV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.ReportInput) (contracts.ReportResult, error) {
		s.calls = append(s.calls, "report")
		return contracts.ReportResult{Outcome: "completed", Summary: "investigated", Report: contracts.ArtifactRef{ID: "report"}}, nil
	}, activity.RegisterOptions{Name: "ReportV1"})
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
	env.RegisterActivityWithOptions(func(ctx context.Context, i contracts.CommitCIInput) (contracts.CIResult, error) {
		s.calls = append(s.calls, "checks")
		s.polls++
		s.checkVisits = append(s.checkVisits, i.Visit)
		out, feedback := "passed", ""
		if s.neverReady || (s.pending && s.polls < 3) {
			out = "pending"
		}
		if s.rejectCI {
			out = "failed"
			feedback = "CI failed"
		}
		return contracts.CIResult{Outcome: out, Checks: contracts.CICheckReport{Status: out, CandidateCommit: i.Candidate.Commit, Feedback: feedback}, Feedback: feedback}, nil
	}, activity.RegisterOptions{Name: "InspectGitHubCIV2"})

	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.AgentReviewInput) (contracts.AgentReviewResult, error) {
		s.reviewFiles = append(s.reviewFiles, i.InstructionFiles)
		s.calls = append(s.calls, "review")
		s.reviewAttempts++
		if s.reviewFailure && s.reviewAttempts == 1 {
			return contracts.AgentReviewResult{}, errors.New("review interrupted")
		}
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
	env.ExecuteWorkflow(Workflow, configuredExecution(t))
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
	if result.Outcome != "approved" || !reflect.DeepEqual(s.calls, []string{"checkout-coder", "implement", "push", "pr", "checks", "checkout-reviewer", "review"}) {
		t.Fatalf("%+v %v", result, s.calls)
	}
}

func TestConfiguredProjectInstructionFiles(t *testing.T) {
	s := &configuredScenario{}
	_, err := runConfigured(t, s)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"IMPLEMENT.md"}}, s.implementationFiles)
	require.Equal(t, [][]string{{"REVIEW.md"}}, s.reviewFiles)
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

func TestAgentRetriesDoNotRepeatCheckout(t *testing.T) {
	for _, test := range []struct {
		name     string
		scenario configuredScenario
		want     []string
	}{
		{"coding", configuredScenario{codeFailure: true}, []string{"checkout-coder", "implement", "implement", "push", "pr", "checks", "checkout-reviewer", "review"}},
		{"review", configuredScenario{reviewFailure: true}, []string{"checkout-coder", "implement", "push", "pr", "checks", "checkout-reviewer", "review", "review"}},
		{"checkout", configuredScenario{checkoutFailure: true}, []string{"checkout-coder", "checkout-coder", "implement", "push", "pr", "checks", "checkout-reviewer", "review"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := runConfigured(t, &test.scenario)
			require.NoError(t, err)
			require.Equal(t, "approved", result.Outcome)
			require.Equal(t, test.want, test.scenario.calls)
		})
	}
}

func TestReviewRevisionsCheckoutEachCandidate(t *testing.T) {
	s := &configuredScenario{rejectReview: true}
	_, err := runConfigured(t, s)
	require.NoError(t, err)
	require.Equal(t, 4, s.checkoutAttempts, "one coder checkout and three candidate checkouts")
	require.Equal(t, 3, s.reviewAttempts)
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
	if s.polls != 3 || !reflect.DeepEqual(s.checkVisits, []int{1, 1, 1}) || len(result.History) != 7 {
		t.Fatalf("polls %v history %d", s.checkVisits, len(result.History))
	}
}
func TestConfiguredPollingDeadline(t *testing.T) {
	s := &configuredScenario{neverReady: true}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	e := configuredExecution(t)
	for n := range e.Definition.Steps {
		if e.Definition.Steps[n].ID == "checks" {
			e.Definition.Steps[n].Poll.Timeout = "45s"
		}
	}
	env.SetTestTimeout(10 * time.Second)
	env.ExecuteWorkflow(Workflow, e)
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
	env.ExecuteWorkflow(Workflow, configuredExecution(t))
	if env.GetWorkflowError() == nil {
		t.Fatal("cancelled workflow completed")
	}
	if s.polls != 1 || s.implementations != 1 {
		t.Fatalf("cancellation scheduled more work: polls=%d implementations=%d", s.polls, s.implementations)
	}
}

func TestConfiguredPRRetry(t *testing.T) {
	s := &configuredScenario{prFailure: true}
	r, err := runConfigured(t, s)
	require.NoError(t, err)
	require.Equal(t, 1, s.implementations)
	require.Equal(t, 1, s.pushes)
	require.Equal(t, 2, s.prs)
	for _, v := range r.History {
		if v.Invocation.StepID == "pull-request" {
			require.JSONEq(t, `"https://github.com/a/b/pull/1"`, string(v.Result.Exports["url"]))
		}
	}
}
func TestFrozenLegacyCISchedulesV1(t *testing.T) {
	data, err := os.ReadFile("testdata/legacy-software-change.yaml")
	require.NoError(t, err)
	d, err := definition.Parse(data)
	require.NoError(t, err)
	e := configuredExecution(t)
	e.Definition = d
	s := &configuredScenario{}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	env.ExecuteWorkflow(Workflow, e)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{"checkout-coder", "implement", "push", "checks", "checkout-reviewer", "review"}, s.calls)
}
func TestConfiguredPRPlacement(t *testing.T) {
	e := configuredExecution(t)
	for n := range e.Definition.Steps {
		if e.Definition.Steps[n].ID == "push" {
			e.Definition.Steps[n].Routes["completed"] = "investigate"
		}
	}
	val := func(v string) contracts.Binding { b, _ := json.Marshal(v); return contracts.Binding{Value: b} }
	e.Definition.Steps = append(e.Definition.Steps, contracts.Step{ID: "investigate", Operation: "agent.run", Worker: "coder", Persona: "coder", With: map[string]contracts.Binding{"result_contract": val("report"), "instructions": val("Investigate"), "task": val("task")}, Routes: map[string]string{"completed": "pull-request"}})
	s := &configuredScenario{}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	s.register(env)
	env.ExecuteWorkflow(Workflow, e)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{"checkout-coder", "implement", "push", "report", "pr", "checks", "checkout-reviewer", "review"}, s.calls)
}
