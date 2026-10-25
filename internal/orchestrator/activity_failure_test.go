package orchestrator

import (
	"errors"
	"testing"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func TestActivityFailuresStopWorkflowBeforeDownstreamEffects(t *testing.T) {
	for _, test := range []struct {
		activity string
		result   any
		before   []string
	}{
		{"CheckoutV1", gitops.CheckoutResult{}, nil},
		{"ImplementV1", agent.ImplementationResult{}, []string{"checkout-coder"}},
		{"CommitWorkspaceV1", gitops.CommitResult{}, []string{"checkout-coder", "implement"}},
		{"PushCandidateV1", gitops.PushResult{}, []string{"checkout-coder", "implement", "commit"}},
		{"CreateGitHubPRV1", githubpr.Result{}, []string{"checkout-coder", "implement", "commit", "push"}},
		{"InspectGitHubCIV1", githubci.Result{}, []string{"checkout-coder", "implement", "commit", "push", "pr"}},
		{"ReviewV1", agent.AgentReviewResult{}, []string{"checkout-coder", "implement", "commit", "push", "pr", "checks", "checkout-reviewer"}},
	} {
		for _, mode := range []string{"exhausted", "nonretryable"} {
			t.Run(test.activity+"/"+mode, func(t *testing.T) {
				var suite testsuite.WorkflowTestSuite
				env := suite.NewTestWorkflowEnvironment()
				s := &configuredScenario{}
				s.register(env)
				attempts := 2
				failure := temporal.NewApplicationError("injected failure", "ProbeFailure")
				if mode == "nonretryable" {
					attempts = 1
					failure = temporal.NewNonRetryableApplicationError("injected failure", "ProbeFailure", nil)
				}
				env.OnActivity(test.activity, mock.Anything, mock.Anything).Return(test.result, failure).Times(attempts)
				env.ExecuteWorkflow(Workflow, configuredExecution(t))
				err := env.GetWorkflowError()
				require.Error(t, err)
				var activityError *temporal.ActivityError
				require.True(t, errors.As(err, &activityError))
				var application *temporal.ApplicationError
				require.ErrorAs(t, activityError.Unwrap(), &application)
				require.Equal(t, "ProbeFailure", application.Type())
				require.Equal(t, test.before, s.calls, "no downstream publication or new graph visit")
				value, err := env.QueryWorkflow(StatusQuery)
				require.NoError(t, err)
				var progress execution.Progress
				require.NoError(t, value.Get(&progress))
				require.Equal(t, "failed", progress.Stage)
				env.AssertExpectations(t)
			})
		}
	}
}
