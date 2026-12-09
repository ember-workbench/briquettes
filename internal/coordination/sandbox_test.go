package coordination

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/mocks"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func sandboxTestEnv() *testsuite.TestWorkflowEnvironment {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(context.Context, sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
		return sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC)}, nil
	}, activity.RegisterOptions{Name: "CreateSandbox"})
	env.RegisterActivityWithOptions(func(context.Context, string, workitems.Repository) (string, error) { return "clone", nil }, activity.RegisterOptions{Name: "StartSandboxClone"})
	env.RegisterActivityWithOptions(func(context.Context, string, string) error { return nil }, activity.RegisterOptions{Name: "ObserveSandboxClone"})
	env.RegisterActivityWithOptions(func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error) {
		return kagent.TaskRef{SessionID: caller().SessionID, TaskID: "notice"}, nil
	}, activity.RegisterOptions{Name: "NotifySandboxOutcome"})
	env.RegisterActivityWithOptions(func(context.Context, string, string) error { return nil }, activity.RegisterOptions{Name: "DeleteSandbox"})
	return env
}
func sandboxInput() WorkItemInput {
	return WorkItemInput{Item: openItem(), SandboxTemplate: &config.SandboxTemplateRef{Namespace: "team", Template: "docs"}}
}
func TestSandboxRequestReturnsBeforePreparationAndJoinsDuplicates(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	env.OnActivity("CreateSandbox", mock.Anything, mock.MatchedBy(func(r sandboxes.CreateRequest) bool { return r.RequestID != "" && r.Template == "docs" })).After(2*time.Second).Return(sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC)}, nil).Once()
	var first, again, done updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "one", &first, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		require.NoError(t, first.rejected)
		require.NoError(t, first.err)
		require.Equal(t, sandboxes.RequestResponse{Status: "preparing"}, first.value)
		env.UpdateWorkflow("request_sandbox", "two", &again, caller())
	}, 1500*time.Millisecond)
	env.RegisterDelayedCallback(func() {
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		require.NotNil(t, item.Sandbox)
		require.Equal(t, "prepared", item.Sandbox.Status)
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, sandboxes.RequestResponse{Status: "preparing"}, again.value)
	env.AssertExpectations(t)
}
func TestSandboxFailureDoesNotRestartCloneOrNotification(t *testing.T) {
	for _, failure := range []string{"clone", "observation", "notification", "busy", "completed"} {
		t.Run(failure, func(t *testing.T) {
			env := sandboxTestEnv()
			env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
			if failure == "clone" {
				env.OnActivity("StartSandboxClone", mock.Anything, "box", mock.Anything).Return("", fmt.Errorf("uncertain start")).Once()
			}
			if failure == "observation" {
				env.OnActivity("ObserveSandboxClone", mock.Anything, "box", "clone").Return(temporal.NewNonRetryableApplicationError("registry lost", "missing", nil)).Once()
			}
			if failure == "notification" {
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(kagent.TaskRef{}, fmt.Errorf("uncertain send")).Once()
			}
			if failure == "busy" {
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(kagent.TaskRef{}, temporal.NewApplicationError("busy", "ConversationNotAccepted")).Once()
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(kagent.TaskRef{TaskID: "notice", SessionID: caller().SessionID}, nil).Once()
			}
			if failure == "completed" {
				env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).After(3*time.Second).Return(sandboxes.RuntimeSandbox{ID: "box", State: "ready"}, nil).Once()
				env.OnActivity("StartSandboxClone", mock.Anything, mock.Anything, mock.Anything).Never()
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Never()
			}
			var first, repeat, done updateResult
			env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "one", &first, caller()) }, time.Second)
			env.RegisterDelayedCallback(func() {
				if failure == "completed" {
					env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
				}
			}, 2*time.Second)
			env.RegisterDelayedCallback(func() {
				if failure != "completed" {
					env.UpdateWorkflow("request_sandbox", "repeat", &repeat, caller())
					value, err := env.QueryWorkflow("work_item")
					require.NoError(t, err)
					var before workitems.WorkItem
					require.NoError(t, value.Get(&before))
					expected := "prepared"
					if failure == "clone" || failure == "observation" {
						expected = "error"
					}
					require.Equal(t, expected, before.Sandbox.Status)
					env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
				}
			}, 6*time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
			require.NoError(t, env.GetWorkflowError())
			var item workitems.WorkItem
			require.NoError(t, env.GetWorkflowResult(&item))
			require.NotNil(t, item.Sandbox)
			require.Equal(t, "deleted", item.Sandbox.Status)
			env.AssertExpectations(t)
		})
	}
}

func TestSandboxCreationRetriesSameRequestAndRejectsInvalidRequests(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	request := sandboxes.CreateRequest{RequestID: "item-1/sandbox", Namespace: "team", Template: "docs"}
	env.OnActivity("CreateSandbox", mock.Anything, request).Return(sandboxes.RuntimeSandbox{}, fmt.Errorf("transient creation")).Once()
	env.OnActivity("CreateSandbox", mock.Anything, request).Return(sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: time.Date(2026, 11, 21, 20, 0, 0, 0, time.UTC)}, nil).Once()
	var rejected, accepted, done updateResult
	env.RegisterDelayedCallback(func() {
		other := caller()
		other.ActorID = "other"
		env.UpdateWorkflow("request_sandbox", "other", &rejected, other)
		env.UpdateWorkflow("request_sandbox", "one", &accepted, caller())
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		require.Error(t, rejected.err)
		require.NoError(t, accepted.err)
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	env.AssertExpectations(t)
}
func TestSandboxWithoutBindingOrRequestDoesNotCreate(t *testing.T) {
	for _, request := range []bool{false, true} {
		t.Run(fmt.Sprint(request), func(t *testing.T) {
			env := sandboxTestEnv()
			env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Never()
			var rejected, done updateResult
			env.RegisterDelayedCallback(func() {
				if request {
					env.UpdateWorkflow("request_sandbox", "one", &rejected, caller())
				}
				env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
			}, time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
			require.NoError(t, env.GetWorkflowError())
			if request {
				require.Error(t, rejected.err)
			}
			env.AssertExpectations(t)
		})
	}
}

func TestExpertSandboxRoutingRequiresUniqueRecordedSession(t *testing.T) {
	for _, scenario := range []string{"shared", "unrelated", "ambiguous", "closed", "preparing", "foreman", "wrong-actor", "platform"} {
		t.Run(scenario, func(t *testing.T) {
			tc := &mocks.Client{}
			s := &Service{Client: tc}
			item := openItem()
			item.Sandbox = &workitems.Sandbox{Status: "prepared"}
			item.Experts = map[string]workitems.ExpertSession{
				"spec": {SessionID: "expert-one"}, "review": {SessionID: "expert-two"},
				"platform": {SessionID: "platform-expert"},
			}
			if scenario == "closed" {
				item.Status = "completed"
			}
			if scenario == "preparing" {
				item.Sandbox.Status = "preparing"
			}
			rows := []*workflowpb.WorkflowExecutionInfo{
				conversationExecution(t, "item-1", item.Foreman.SessionID, "expert-one", "expert-two", "platform-expert"),
			}
			tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{item}, nil)
			if scenario == "ambiguous" {
				rows = append(rows, conversationExecution(t, "item-2", "expert-one"))
				tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-2", "", "work_item").Return(encoded{item}, nil)
			}
			tc.On("ListWorkflow", mock.Anything, mock.Anything).Return(&workflowservice.ListWorkflowExecutionsResponse{Executions: rows}, nil)
			who := caller()
			who.SessionID = "expert-one"
			if scenario == "foreman" || scenario == "wrong-actor" {
				who = caller()
			}
			if scenario == "wrong-actor" {
				who.ActorID = "other-actor"
			}
			if scenario == "unrelated" {
				who.SessionID = "other"
			}
			if scenario == "platform" {
				who.SessionID = "platform-expert"
			}
			canResolve := scenario == "shared" || scenario == "preparing" || scenario == "foreman" || scenario == "platform"
			if canResolve {
				tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "sandbox_binding", mock.Anything).Return(encoded{sandboxes.Binding{SandboxID: "box", CheckoutPath: "/data/workspace/repository", Status: item.Sandbox.Status}}, nil)
			}
			binding, err := s.ResolveSandbox(t.Context(), who)
			if canResolve {
				require.NoError(t, err)
				require.Equal(t, "box", binding.SandboxID)
				require.Equal(t, item.Sandbox.Status, binding.Status)
			} else {
				require.Error(t, err)
			}
			if scenario == "shared" {
				who.SessionID = "expert-two"
				second, err := s.ResolveSandbox(t.Context(), who)
				require.NoError(t, err)
				require.Equal(t, binding.SandboxID, second.SandboxID)
			}
		})
	}
}

func TestSandboxDiscoveryQueriesOnlyAuthoritativeConversationCandidates(t *testing.T) {
	for _, scenario := range []string{"unrelated", "stale", "ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			tc := &mocks.Client{}
			s := &Service{Client: tc}
			item := openItem()
			item.Sandbox = &workitems.Sandbox{Status: "prepared"}
			item.Experts = map[string]workitems.ExpertSession{"spec": {SessionID: "expert-one"}}
			first := conversationExecution(t, "unrelated", "other-session")
			if scenario != "unrelated" {
				first = conversationExecution(t, "item-2", "expert-one")
				candidate := item
				candidate.ID = "item-2"
				if scenario == "stale" {
					candidate.Experts = nil
				}
				tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-2", "", "work_item").Return(encoded{candidate}, nil).Once()
			}
			tc.On("ListWorkflow", mock.Anything, mock.MatchedBy(func(r *workflowservice.ListWorkflowExecutionsRequest) bool {
				return len(r.NextPageToken) == 0
			})).Return(&workflowservice.ListWorkflowExecutionsResponse{
				Executions: []*workflowpb.WorkflowExecutionInfo{first}, NextPageToken: []byte("next"),
			}, nil).Once()
			tc.On("ListWorkflow", mock.Anything, mock.MatchedBy(func(r *workflowservice.ListWorkflowExecutionsRequest) bool {
				return string(r.NextPageToken) == "next"
			})).Return(&workflowservice.ListWorkflowExecutionsResponse{
				Executions: []*workflowpb.WorkflowExecutionInfo{conversationExecution(t, "item-1", "expert-one")},
			}, nil).Once()
			tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{item}, nil).Once()
			if scenario != "ambiguous" {
				tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "sandbox_binding", "expert-one").Return(encoded{sandboxes.Binding{SandboxID: "box", Status: "prepared"}}, nil).Once()
			}
			who := caller()
			who.SessionID = "expert-one"
			binding, err := s.ResolveSandbox(t.Context(), who)
			if scenario == "ambiguous" {
				require.ErrorIs(t, err, workitems.ErrInvalid)
			} else {
				require.NoError(t, err)
				require.Equal(t, "box", binding.SandboxID)
			}
			tc.AssertNotCalled(t, "QueryWorkflow", mock.Anything, "briquettes-work-item-unrelated", "", "work_item")
			tc.AssertExpectations(t)
		})
	}
}

func TestSandboxDiscoveryRejectsNonadvancingPagination(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	tc.On("ListWorkflow", mock.Anything, mock.Anything).Return(&workflowservice.ListWorkflowExecutionsResponse{NextPageToken: []byte("same")}, nil).Twice()
	_, err := s.ResolveSandbox(t.Context(), caller())
	require.ErrorIs(t, err, workitems.ErrUnavailable)
	tc.AssertExpectations(t)
}

func TestCompletedItemStopsPreparationRetries(t *testing.T) {
	env := sandboxTestEnv()
	calls := 0
	env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(func(context.Context, sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
		calls++
		return sandboxes.RuntimeSandbox{}, fmt.Errorf("temporarily unavailable")
	})
	var requested, done updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "one", &requested, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 1500*time.Millisecond)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, 1, calls)
}
func TestSandboxExpiryAndUncertainStartProduceUsefulPublicOutcomes(t *testing.T) {
	for _, scenario := range []string{"expired", "expired-busy", "start-timeout"} {
		t.Run(scenario, func(t *testing.T) {
			env := sandboxTestEnv()
			start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
			env.SetStartTime(start)
			if scenario == "expired" || scenario == "expired-busy" {
				env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: start.Add(3 * time.Second)}, nil)
				if scenario == "expired" {
					env.OnActivity("ObserveSandboxClone", mock.Anything, "box", "clone").After(3 * time.Second).Return(nil)
				} else {
					attempts := 0
					var previous kagent.ConversationNotice
					env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
						attempts++
						if previous.Message != "" && previous.Message != r.Message {
							require.NotEqual(t, previous.MessageID, r.MessageID)
						}
						previous = r
						if attempts < 3 {
							return kagent.TaskRef{}, temporal.NewApplicationError("busy", "ConversationNotAccepted")
						}
						require.Contains(t, r.Message, "failed")
						return kagent.TaskRef{TaskID: "notice", SessionID: caller().SessionID}, nil
					})
				}
			} else {
				env.OnActivity("StartSandboxClone", mock.Anything, "box", mock.Anything).Return("", temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, nil))
			}
			var requested, done updateResult
			env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "one", &requested, caller()) }, time.Second)
			env.RegisterDelayedCallback(func() {
				value, err := env.QueryWorkflow("work_item")
				require.NoError(t, err)
				var before workitems.WorkItem
				require.NoError(t, value.Get(&before))
				require.Equal(t, "error", before.Sandbox.Status)
				if scenario == "start-timeout" {
					require.Contains(t, before.Sandbox.Error, "may have started")
					require.NotContains(t, before.Sandbox.Error, "ActivityID")
				}
				env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
			}, 6*time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
			require.NoError(t, env.GetWorkflowError())
			var item workitems.WorkItem
			require.NoError(t, env.GetWorkflowResult(&item))
			require.Equal(t, "deleted", item.Sandbox.Status)
			require.Empty(t, item.Sandbox.Error)
		})
	}
}
func TestSandboxBindingQueryChecksCurrentMembership(t *testing.T) {
	env := sandboxTestEnv()
	input := sandboxInput()
	input.Item.Sandbox = &workitems.Sandbox{Status: "prepared"}
	input.Item.Experts = map[string]workitems.ExpertSession{"spec": {SessionID: "expert"}}
	env.RegisterDelayedCallback(func() {
		v, err := env.QueryWorkflow("sandbox_binding", "expert")
		require.NoError(t, err)
		var b sandboxes.Binding
		require.NoError(t, v.Get(&b))
		require.Equal(t, "prepared", b.Status)
		_, err = env.QueryWorkflow("sandbox_binding", caller().SessionID)
		require.NoError(t, err)
		_, err = env.QueryWorkflow("sandbox_binding", "other")
		require.Error(t, err)
		var done updateResult
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, input)
	require.NoError(t, env.GetWorkflowError())
	_, err := env.QueryWorkflow("sandbox_binding", "expert")
	require.Error(t, err)
}
