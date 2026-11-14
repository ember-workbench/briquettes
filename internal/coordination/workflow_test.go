package coordination

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

type fakeRemote struct {
	mu        sync.Mutex
	sends     []kagent.SendRequest
	fetches   []kagent.TaskRequest
	decisions []workitems.ForemanResult
	report    *workitems.Report
	rawResult []byte
}

func (f *fakeRemote) Card(_ context.Context, name string, _ config.AgentRef) (kagent.AgentOption, error) {
	return kagent.AgentOption{Name: name, Description: "A researcher."}, nil
}
func (f *fakeRemote) Send(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, r)
	session := r.ContextID
	if session == "" {
		session = "private-session-" + r.InvocationID
	}
	return kagent.TaskRef{TaskID: "private-task-" + r.InvocationID, ContextID: session}, nil
}
func (f *fakeRemote) Task(_ context.Context, r kagent.TaskRequest) (kagent.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetches = append(f.fetches, r)
	result := kagent.TaskSnapshot{Done: true}
	if f.rawResult != nil {
		result.Result = f.rawResult
		return result, nil
	}
	if r.Target.Name == "foreman" {
		if len(f.decisions) > 0 {
			decision := f.decisions[0]
			f.decisions = f.decisions[1:]
			result.Result, _ = json.Marshal(decision)
		}
	} else {
		result.Result, _ = json.Marshal(f.report)
	}
	return result, nil
}
func testInput() Input {
	return Input{Item: workitems.WorkItem{ID: "work-1", Title: "Task", Description: "Summarize the proposal.", Repository: workitems.Repository{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Status: "open", Delegations: []workitems.Delegation{}}, Foreman: config.AgentRef{Namespace: "ns", Name: "foreman"}, Agents: map[string]config.AgentRef{"researcher": {Namespace: "ns", Name: "researcher"}}, CallbackBaseURL: "http://briquettes"}
}
func newEnvironment(t *testing.T, decisions ...workitems.ForemanResult) (*testsuite.TestWorkflowEnvironment, *fakeRemote) {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	remote := &fakeRemote{decisions: decisions, report: &workitems.Report{Summary: "Research report."}}
	Register(env, remote)
	// A broken coordination loop must fail promptly in virtual time.
	env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 10*time.Second)
	return env, remote
}
func notify(env *testsuite.TestWorkflowEnvironment, id, session string) {
	env.SignalWorkflow("invocation_changed", Notification{InvocationID: id, TaskID: "private-task-" + id, ContextID: "private-session-" + session})
}
func delegateResult() workitems.ForemanResult {
	return workitems.ForemanResult{Action: "delegate", Agent: "researcher", Instructions: "Summarize the proposal."}
}
func completeResult() workitems.ForemanResult {
	return workitems.ForemanResult{Action: "complete", Summary: "Finished."}
}
func at(env *testsuite.TestWorkflowEnvironment, second int, id, session string) {
	env.RegisterDelayedCallback(func() { notify(env, id, session) }, time.Duration(second)*time.Second)
}

func TestForemanResultDelegatesAndCompletesThroughCallbacks(t *testing.T) {
	env, remote := newEnvironment(t, delegateResult(), completeResult())
	at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
	env.RegisterDelayedCallback(func() {
		value, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, value.Get(&item))
		require.Len(t, item.Delegations, 1)
		require.Equal(t, "outstanding", item.Delegations[0].Status)
		require.Nil(t, item.Delegations[0].Result)
		notify(env, "work-1-invocation-2", "work-1-invocation-2")
	}, 2*time.Second)
	// Old callbacks cannot refetch a report or repeat its decision.
	at(env, 3, "work-1-invocation-2", "work-1-invocation-2")
	at(env, 4, "work-1-invocation-3", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	require.NoError(t, env.GetWorkflowError())
	var final workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&final))
	require.Equal(t, "completed", final.Status)
	require.Equal(t, "Finished.", final.Summary)
	require.Len(t, final.Delegations, 1)
	require.Equal(t, "work-1-delegation-1", final.Delegations[0].ID)
	require.Equal(t, "work-1-invocation-2", final.Delegations[0].InvocationID)
	require.Equal(t, "Research report.", final.Delegations[0].Result.Summary)
	remote.mu.Lock()
	defer remote.mu.Unlock()
	require.Len(t, remote.sends, 3)
	require.Len(t, remote.fetches, 3)
	require.Contains(t, remote.sends[0].Message, `\"action\":\"delegate\"`)
	require.Contains(t, remote.sends[0].Message, `\"action\":\"complete\"`)
	require.Contains(t, remote.sends[1].Message, `{"summary":"<your result>"}`)
	require.Contains(t, remote.sends[1].Message, "Summarize the proposal.")
	require.Equal(t, "private-session-work-1-invocation-1", remote.sends[2].ContextID)
	var delivered workitems.WorkItem
	require.NoError(t, json.Unmarshal([]byte(remote.sends[2].Message), &delivered))
	require.Equal(t, "Research report.", delivered.Delegations[0].Result.Summary)
	body, err := json.Marshal(delivered)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-")
}

func TestForemanCanCompleteWithoutDelegating(t *testing.T) {
	env, remote := newEnvironment(t, completeResult())
	at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	require.NoError(t, env.GetWorkflowError())
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Equal(t, "completed", item.Status)
	require.Empty(t, item.Delegations)
	require.Len(t, remote.sends, 1)
}

func TestCallbackBeforeSendReturnIsRetained(t *testing.T) {
	env, remote := newEnvironment(t, delegateResult(), completeResult())
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.InvocationID == "work-1-invocation-1" })).After(3 * time.Second).Return(func(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) { return remote.Send(ctx, r) }).Once()
	env.OnActivity("Send", mock.Anything, mock.Anything).Return(func(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) { return remote.Send(ctx, r) })
	at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
	at(env, 4, "work-1-invocation-2", "work-1-invocation-2")
	at(env, 5, "work-1-invocation-3", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	require.NoError(t, env.GetWorkflowError())
	require.Len(t, remote.sends, 3)
}

func TestInvalidForemanResultDoesNotDispatchWork(t *testing.T) {
	for _, decision := range []workitems.ForemanResult{{Action: "delegate", Agent: "not-configured", Instructions: "Task"}, {Action: "wait"}, {Action: "complete"}} {
		t.Run(fmt.Sprintf("%s-%s", decision.Action, decision.Agent), func(t *testing.T) {
			env, remote := newEnvironment(t, decision)
			at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
			env.ExecuteWorkflow(Workflow, testInput())
			require.Error(t, env.GetWorkflowError())
			require.Len(t, remote.sends, 1)
		})
	}
}

func TestCompletedTurnRequiresStructuredResult(t *testing.T) {
	env, remote := newEnvironment(t)
	at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	require.Error(t, env.GetWorkflowError())
	require.Len(t, remote.sends, 1)
}

func TestMismatchedCallbackCannotApplyDecision(t *testing.T) {
	env, remote := newEnvironment(t, completeResult())
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow("invocation_changed", Notification{InvocationID: "work-1-invocation-1", TaskID: "wrong-task", ContextID: "wrong-session"})
	}, time.Second)
	at(env, 2, "work-1-invocation-1", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	require.NoError(t, env.GetWorkflowError())
	require.Len(t, remote.fetches, 1)
}

func TestInvocationBudgetIncludesEveryForemanTurn(t *testing.T) {
	for _, finish := range []bool{false, true} {
		t.Run(fmt.Sprintf("complete-fifth=%t", finish), func(t *testing.T) {
			last := delegateResult()
			if finish {
				last = completeResult()
			}
			env, remote := newEnvironment(t, delegateResult(), delegateResult(), last)
			for i := 1; i <= 5; i++ {
				id := fmt.Sprintf("work-1-invocation-%d", i)
				session := id
				if i%2 != 0 {
					session = "work-1-invocation-1"
				}
				at(env, i, id, session)
			}
			env.ExecuteWorkflow(Workflow, testInput())
			require.Len(t, remote.sends, 5)
			if finish {
				require.NoError(t, env.GetWorkflowError())
			} else {
				var app *temporal.ApplicationError
				require.ErrorAs(t, env.GetWorkflowError(), &app)
				require.Equal(t, "InvocationLimitExceeded", app.Type())
				require.True(t, app.NonRetryable())
			}
		})
	}
}

func TestUncertainSendIsNotRetried(t *testing.T) {
	env, _ := newEnvironment(t)
	env.OnActivity("Send", mock.Anything, mock.Anything).Return(kagent.TaskRef{}, fmt.Errorf("uncertain submission")).Once()
	env.ExecuteWorkflow(Workflow, testInput())
	require.Error(t, env.GetWorkflowError())
	env.AssertExpectations(t)
}

func TestMalformedAnswerReachesApplicationValidationAfterActivityRecording(t *testing.T) {
	env, remote := newEnvironment(t)
	remote.rawResult = []byte("Not JSON")
	at(env, 1, "work-1-invocation-1", "work-1-invocation-1")
	env.ExecuteWorkflow(Workflow, testInput())
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, env.GetWorkflowError(), &appErr)
	require.Equal(t, "InvalidRequest", appErr.Type())
	require.Contains(t, appErr.Message(), "invalid foreman result")
	require.Len(t, remote.fetches, 1)
	require.Len(t, remote.sends, 1)
}
