package orchestrator

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"go.temporal.io/sdk/worker"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
)

type configuredScenario struct {
	reviewInputs                                 []review.Input
	reportInputs                                 []report.Input
	preparations                                 []codevisit.CheckoutInput
	codeInputs                                   []implement.Input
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

func configuredExecution(t *testing.T) executionmodel.Snapshot {
	t.Helper()
	data, err := os.ReadFile("../../../tests/fixtures/workflows/software-change/workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := definition.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return executionmodel.Snapshot{ExecutionID: "job", Request: executionmodel.RequestContext{Workflow: d.Name}, Digest: "digest", Definition: d, Inputs: map[string]string{"repository": "https://github.com/a/b.git", "base_branch": "main", "working_branch": "factory/job", "task_title": "fix"}, Workers: map[string]definition.WorkerDescriptor{
		"coder": {ID: "coder", Queue: "coder", Revision: "1", WorkspaceGroup: "coder"}, "reviewer": {ID: "reviewer", Queue: "reviewer", Revision: "1", WorkspaceGroup: "reviewer"}, "github": {ID: "github", Queue: "github", Revision: "1"},
	}}
}

func TestProgressIdentifiesSelectedRepositoryWorkflow(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	scenario := &configuredScenario{}
	scenario.register(env)
	snapshot := configuredExecution(t)
	snapshot.Request.Workflow = "maintenance"
	env.ExecuteWorkflow(Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	value, err := env.QueryWorkflow(StatusQuery)
	require.NoError(t, err)
	var progress executionmodel.Progress
	require.NoError(t, value.Get(&progress))
	require.Equal(t, "maintenance", progress.Workflow)
}

func (s *configuredScenario) register(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CheckoutInput) (codevisit.CheckoutResult, error) {
		s.calls = append(s.calls, "checkout-"+i.WorkerID)
		s.checkoutAttempts++
		s.preparations = append(s.preparations, i)
		if s.checkoutFailure && s.checkoutAttempts == 1 {
			return codevisit.CheckoutResult{}, errors.New("checkout interrupted")
		}
		source := codevisit.CandidateRef{Repository: i.Repository, BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000a", WorkingBranch: i.WorkingBranch}
		if i.Candidate != nil {
			source = *i.Candidate
		}
		return codevisit.CheckoutResult{Outcome: "completed", Workspace: i.Workspace, Candidate: source}, nil
	}, activity.RegisterOptions{Name: "CheckoutV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i implement.Input) (implement.Result, error) {
		s.codeInputs = append(s.codeInputs, i)
		s.calls = append(s.calls, "implement")
		s.codeAttempts++
		if s.codeFailure && s.codeAttempts == 1 {
			return implement.Result{}, errors.New("agent interrupted")
		}
		s.implementations++
		s.feedback = append(s.feedback, i.Feedback)
		return implement.Result{Workspace: i.Workspace, Outcome: "completed", Summary: "done", CommitTitle: "fix: task"}, nil
	}, activity.RegisterOptions{Name: "ImplementV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
		s.calls = append(s.calls, "commit")
		return codevisit.CommitResult{Workspace: i.Workspace, Outcome: "committed", Candidate: codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: fixtureCommit(i.Workspace.Name, i.Visit), WorkingBranch: "factory/job"}}, nil
	}, activity.RegisterOptions{Name: "CommitWorkspaceV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.PushInput) (codevisit.PushResult, error) {
		s.calls = append(s.calls, "push")
		s.pushes++
		if s.pushFailure && s.pushes == 1 {
			return codevisit.PushResult{}, errors.New("network interrupted")
		}
		return codevisit.PushResult{Outcome: "completed", Candidate: i.Candidate, Workspace: i.Workspace}, nil
	}, activity.RegisterOptions{Name: "PushCandidateV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i githubpr.Input) (githubpr.Result, error) {
		s.calls = append(s.calls, "pr")
		s.prs++
		if s.prFailure && s.prs == 1 {
			return githubpr.Result{}, errors.New("PR network error")
		}
		return githubpr.Result{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: "CreateGitHubPRV1"})
	env.RegisterActivityWithOptions(func(_ context.Context, i report.Input) (report.Result, error) {
		s.calls = append(s.calls, "report")
		s.reportInputs = append(s.reportInputs, i)
		return report.Result{Workspace: i.Workspace, Outcome: "completed", Summary: "investigated", Report: artifact.Ref{ID: strings.Repeat("a", 64), Digest: strings.Repeat("a", 64), MediaType: "text/plain"}}, nil
	}, activity.RegisterOptions{Name: "ReportV1"})
	env.RegisterActivityWithOptions(func(ctx context.Context, i githubci.Input) (githubci.Result, error) {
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
		return githubci.Result{Candidate: i.Candidate, Outcome: out, Checks: githubci.CheckReport{Status: out, CandidateCommit: i.Candidate.Commit, Feedback: feedback}, Feedback: feedback}, nil
	}, activity.RegisterOptions{Name: "InspectGitHubCIV1"})

	env.RegisterActivityWithOptions(func(_ context.Context, i review.Input) (review.Result, error) {
		s.reviewInputs = append(s.reviewInputs, i)
		s.calls = append(s.calls, "review")
		s.reviewAttempts++
		if s.reviewFailure && s.reviewAttempts == 1 {
			return review.Result{}, errors.New("review interrupted")
		}
		out, feedback := "approved", "looks good"
		if s.rejectReview {
			out, feedback = "changes_requested", "fix the bug"
		}
		return review.Result{Workspace: i.Workspace, Outcome: out, Summary: "reviewed", Feedback: feedback, CommitTitle: "fix: task"}, nil
	}, activity.RegisterOptions{Name: "ReviewV1"})
}

func runConfigured(t *testing.T, s *configuredScenario) (executionmodel.Result, error) {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	s.register(env)
	env.ExecuteWorkflow(Workflow, configuredExecution(t))
	var result executionmodel.Result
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
	if result.Outcome != "approved" || !reflect.DeepEqual(s.calls, []string{"checkout-coder", "implement", "commit", "push", "pr", "checks", "checkout-reviewer", "review"}) {
		t.Fatalf("%+v %v", result, s.calls)
	}
}

func TestConfiguredStepNamesDoNotSelectBehavior(t *testing.T) {
	e := configuredExecution(t)
	names := map[string]string{"prepare": "prepare-files", "commit": "save-code", "push": "publish-code", "prepare-review": "prepare-assessment", "implement": "edit-source", "pull-request": "publish-request", "checks": "validate-source", "review": "assess-source"}
	e.Definition.Start = names[e.Definition.Start]
	for i := range e.Definition.Steps {
		s := &e.Definition.Steps[i]
		s.ID = names[s.ID]
		for outcome, target := range s.Routes {
			if name, ok := names[target]; ok {
				s.Routes[outcome] = name
			}
		}
		for key, binding := range s.With {
			for old, name := range names {
				binding.From = strings.ReplaceAll(binding.From, "steps."+old+".", "steps."+name+".")
			}
			s.With[key] = binding
		}
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	s := &configuredScenario{}
	s.register(env)
	env.ExecuteWorkflow(Workflow, e)
	require.NoError(t, env.GetWorkflowError())
	var result executionmodel.Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "approved", result.Outcome)
	require.Equal(t, []string{"checkout-coder", "implement", "commit", "push", "pr", "checks", "checkout-reviewer", "review"}, s.calls)
	require.Equal(t, "coder-files", s.preparations[0].Workspace.Name)
	require.Equal(t, "reviewer-files", s.preparations[1].Workspace.Name)
}

func TestReportOperationSkipsGitActivities(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	env.RegisterActivityWithOptions(func(_ context.Context, i report.Input) (report.Result, error) {
		return report.Result{Workspace: i.Workspace, Outcome: "completed", Summary: "done", Report: artifact.Ref{ID: strings.Repeat("a", 64), Digest: strings.Repeat("a", 64), MediaType: "text/plain"}}, nil
	}, activity.RegisterOptions{Name: "ReportV1"})
	e := configuredExecution(t)
	e.Definition.Start = "investigate"
	e.Definition.Steps = []definition.Step{{ID: "investigate", Type: "agent.report", Worker: "coder", Workspace: "coder-files", With: map[string]stepcontract.Binding{"task_title": {Value: json.RawMessage(`"investigate"`)}}, Routes: map[string]string{"completed": "end:done"}}}
	env.ExecuteWorkflow(Workflow, e)
	require.NoError(t, env.GetWorkflowError())
}

func TestConfiguredInlineInstructions(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	scenario := &configuredScenario{}
	scenario.register(env)
	env.ExecuteWorkflow(Workflow, configuredExecution(t))
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, "Implement the task.", scenario.codeInputs[0].Instructions)
	require.Equal(t, "Review the task.", scenario.reviewInputs[0].Instructions)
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
		{"coding", configuredScenario{codeFailure: true}, []string{"checkout-coder", "implement", "implement", "commit", "push", "pr", "checks", "checkout-reviewer", "review"}},
		{"review", configuredScenario{reviewFailure: true}, []string{"checkout-coder", "implement", "commit", "push", "pr", "checks", "checkout-reviewer", "review", "review"}},
		{"checkout", configuredScenario{checkoutFailure: true}, []string{"checkout-coder", "checkout-coder", "implement", "commit", "push", "pr", "checks", "checkout-reviewer", "review"}},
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
	require.Error(t, err)
	require.Equal(t, 4, s.checkoutAttempts, "one initial preparation and three review preparations")
	require.Equal(t, 3, s.reviewAttempts)
}
func TestConfiguredBoundedRevision(t *testing.T) {
	for _, ci := range []bool{false, true} {
		t.Run(fmt.Sprint(ci), func(t *testing.T) {
			s := &configuredScenario{rejectCI: ci, rejectReview: !ci}
			_, err := runConfigured(t, s)
			var app *temporal.ApplicationError
			require.ErrorAs(t, err, &app)
			require.Equal(t, "StepVisitLimitExceeded", app.Type())
			require.True(t, app.NonRetryable())
			require.Contains(t, app.Message(), "implement")
			require.Contains(t, app.Message(), "3")
			require.Contains(t, app.Message(), "changes_requested")
			var details VisitLimitDetails
			require.NoError(t, app.Details(&details))
			require.Equal(t, "implement", details.StepID)
			require.Equal(t, 3, details.MaxVisits)
			require.Equal(t, "changes_requested", details.Outcome)
			wantFeedback := `"fix the bug"`
			if ci {
				wantFeedback = `"CI failed"`
			}
			require.JSONEq(t, wantFeedback, string(details.LastResult.Exports["feedback"]))
			require.Equal(t, 3, s.implementations)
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
	if s.polls != 3 || !reflect.DeepEqual(s.checkVisits, []int{1, 1, 1}) || len(result.Visits) != 8 {
		t.Fatalf("polls %v history %d", s.checkVisits, len(result.Visits))
	}
}
func TestConfiguredPollingDeadline(t *testing.T) {
	s := &configuredScenario{neverReady: true}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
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
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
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
	for _, v := range r.Visits {
		if v.Invocation.StepID == "pull-request" {
			require.JSONEq(t, `"https://github.com/a/b/pull/1"`, string(v.Result.Exports["url"]))
		}
	}
}
func TestConfiguredPRPlacement(t *testing.T) {
	e := configuredExecution(t)
	for n := range e.Definition.Steps {
		if e.Definition.Steps[n].ID == "push" {
			e.Definition.Steps[n].Routes["completed"] = "investigate"
		}
	}
	for n := range e.Definition.Steps {
		if e.Definition.Steps[n].ID == "pull-request" {
			e.Definition.Steps[n].With["candidate"] = stepcontract.Binding{From: "steps.push.candidate"}
			e.Definition.Steps[n].With["body"] = stepcontract.Binding{From: "steps.implement.summary"}
		}
	}
	val := func(v string) stepcontract.Binding { b, _ := json.Marshal(v); return stepcontract.Binding{Value: b} }
	e.Definition.Steps = append(e.Definition.Steps, definition.Step{ID: "investigate", Type: "agent.report", Worker: "coder", Workspace: "coder-files", With: map[string]stepcontract.Binding{"instructions": val("Investigate"), "task_title": val("task_title")}, Routes: map[string]string{"completed": "pull-request"}})
	s := &configuredScenario{}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	s.register(env)
	env.ExecuteWorkflow(Workflow, e)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{"checkout-coder", "implement", "commit", "push", "report", "pr", "checks", "checkout-reviewer", "review"}, s.calls)
}

func TestExplicitPublicationHasIndependentRetries(t *testing.T) {
	for _, kind := range []string{"implementation", "review"} {
		t.Run(kind, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
			registerWorkspaceManagement(env)
			s := &configuredScenario{}
			s.register(env)
			commits := 0
			env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
				commits++
				want := "fix: task\n\nSummary:\ndone"
				if kind == "review" {
					want = "fix: task\n\nSummary:\nreviewed\n\nReview feedback:\nlooks good"
				}
				require.Equal(t, want, i.CommitMessage)
				if commits == 1 {
					return codevisit.CommitResult{}, errors.New("transient commit failure")
				}
				return codevisit.CommitResult{Workspace: i.Workspace, Outcome: "committed", Candidate: codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000c", WorkingBranch: "factory/job"}}, nil
			}, activity.RegisterOptions{Name: "CommitWorkspaceV1", DisableAlreadyRegisteredCheck: true})
			e := configuredExecution(t)
			step := e.Definition.Steps[1]
			step.ID = "agent"
			step.Routes = map[string]string{"completed": "commit"}
			if kind == "review" {
				delete(step.With, "feedback")
				step.Type = "agent.review"
				step.With["candidate"] = stepcontract.Binding{Value: json.RawMessage(`{"commit":"input"}`)}
				step.Routes = map[string]string{"approved": "commit", "changes_requested": "end:changes_requested"}
			}
			delete(step.With, "candidate")
			if kind == "review" {
				step.With["candidate"] = stepcontract.Binding{Value: json.RawMessage(`{"repository":"https://github.com/a/b.git","base_commit":"000000000000000000000000000000000000000a","commit":"000000000000000000000000000000000000000b","working_branch":"factory/job"}`)}
				delete(step.With, "repository")
				delete(step.With, "base_branch")
				delete(step.With, "working_branch")
			}
			e.Definition.Start = step.ID
			commit, push := e.Definition.Steps[2], e.Definition.Steps[3]
			commit.With["commit_title"] = stepcontract.Binding{From: "steps.agent.commit_title"}
			commit.With["summary"] = stepcontract.Binding{From: "steps.agent.summary"}
			if kind == "review" {
				commit.With["feedback"] = stepcontract.Binding{From: "steps.agent.feedback"}
			}
			push.Routes["completed"] = "end:approved"
			e.Definition.Steps = []definition.Step{step, commit, push}
			s.pushFailure = true
			env.ExecuteWorkflow(Workflow, e)
			require.NoError(t, env.GetWorkflowError())
			require.Equal(t, 2, commits)
			require.Equal(t, 2, s.pushes)
			require.Equal(t, 1, s.codeAttempts+s.reviewAttempts)
			var result executionmodel.Result
			require.NoError(t, env.GetWorkflowResult(&result))
			require.Len(t, result.Visits, 3)
			require.Contains(t, result.Visits[2].Result.Exports, "candidate")
			require.JSONEq(t, `"fix: task"`, string(result.Visits[0].Result.Exports["commit_title"]))
		})
	}
}

func TestFeedbackRevisitsReuseWorkspace(t *testing.T) {
	for _, ci := range []bool{true, false} {
		t.Run(fmt.Sprint(ci), func(t *testing.T) {
			s := &configuredScenario{rejectCI: ci, rejectReview: !ci}
			_, err := runConfigured(t, s)
			require.Error(t, err)
			require.Len(t, s.codeInputs, 3)
			for _, input := range s.codeInputs[1:] {
				require.Equal(t, s.codeInputs[0].Workspace, input.Workspace)
				require.NotEmpty(t, input.Feedback)
				require.Nil(t, input.Candidate, "the activity resolves the directory's current source")
			}
			for _, input := range s.preparations {
				require.NoError(t, input.Workspace.ValidateFor(input.Invocation, input.WorkerID))
			}
		})
	}
}

func TestFrozenAgentSettingsSurviveCodeRetriesAndReview(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	scenario := &configuredScenario{codeFailure: true, reviewFailure: true}
	scenario.register(env)
	snapshot := configuredExecution(t)
	snapshot.AgentSettings = map[string]*agentconfig.Runtime{
		"implement": {Harness: "codex", Model: "frozen-coder", ReasoningEffort: "high", Provider: agentconfig.Provider{URL: "https://frozen.example/v1", APIKeyEnv: "MODEL_KEY"}, MCPServers: map[string]agentconfig.MCPServer{"trollee": {URL: "https://frozen.example/mcp", Tools: []string{"ListIssues"}}}},
		"review":    {Harness: "codex", Model: "frozen-reviewer", MCPServers: map[string]agentconfig.MCPServer{}},
	}
	env.ExecuteWorkflow(Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	require.Len(t, scenario.codeInputs, 2)
	require.Len(t, scenario.reviewInputs, 2)
	for _, input := range scenario.codeInputs {
		require.Equal(t, snapshot.AgentSettings["implement"], input.Runtime)
	}
	for _, input := range scenario.reviewInputs {
		require.Equal(t, snapshot.AgentSettings["review"], input.Runtime)
	}
}

func TestFrozenAgentSettingsReachReport(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	scenario := &configuredScenario{}
	scenario.register(env)
	snapshot := configuredExecution(t)
	snapshot.Definition.Start = "investigate"
	snapshot.Definition.Steps = []definition.Step{{ID: "investigate", Type: "agent.report", Worker: "coder", Workspace: "coder-files", With: map[string]stepcontract.Binding{"task_title": {Value: json.RawMessage(`"task"`)}}, Routes: map[string]string{"completed": "end:approved"}}}
	snapshot.AgentSettings = map[string]*agentconfig.Runtime{"investigate": {Harness: "codex", Model: "report-model"}}
	env.ExecuteWorkflow(Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	require.Len(t, scenario.reportInputs, 1)
	require.Equal(t, snapshot.AgentSettings["investigate"], scenario.reportInputs[0].Runtime)
}

func fixtureCommit(step string, visit int) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s:%d", step, visit)))
	return fmt.Sprintf("%x", sum)
}
