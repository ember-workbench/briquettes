package integration

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/mocks"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/coordination"
)

// memoryTemporal substitutes only the Temporal service transport. Each execution
// still runs the production workflow/activities in the official SDK environment.
type memoryTemporal struct {
	client *mocks.Client
	mu     sync.Mutex
	runs   map[string]*memoryRun
	remote coordination.Remote
}
type memoryRun struct {
	client.WorkflowRun
	env  *testsuite.TestWorkflowEnvironment
	done chan struct{}
	memo *commonpb.Memo
}

func (r *memoryRun) Get(ctx context.Context, target any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.done:
		if err := r.env.GetWorkflowError(); err != nil {
			return err
		}
		return r.env.GetWorkflowResult(target)
	}
}

type memoryValue struct{ value any }

func (v memoryValue) HasValue() bool { return v.value != nil }
func (v memoryValue) Get(target any) error {
	if target == nil {
		return nil
	}
	b, err := json.Marshal(v.value)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

type memoryUpdate struct {
	client.WorkflowUpdateHandle
	done  chan struct{}
	value any
	err   error
}

func (u *memoryUpdate) Accept()          {}
func (u *memoryUpdate) Reject(err error) { u.err = err; close(u.done) }
func (u *memoryUpdate) Complete(value any, err error) {
	// Temporal serializes the result before resuming workflow execution. Preserve
	// that boundary instead of sharing mutable workflow pointers with HTTP/MCP.
	body, encodeErr := json.Marshal(value)
	if err == nil {
		err = encodeErr
	}
	u.value = json.RawMessage(body)
	u.err = err
	close(u.done)
}
func (u *memoryUpdate) Get(ctx context.Context, target any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-u.done:
		if u.err != nil {
			return u.err
		}
		return (memoryValue{u.value}).Get(target)
	}
}

func newMemoryTemporal(t *testing.T) *memoryTemporal {
	t.Helper()
	m := &memoryTemporal{client: &mocks.Client{}, runs: map[string]*memoryRun{}}
	m.client.On("ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(func(_ context.Context, options client.StartWorkflowOptions, name any, args ...any) (client.WorkflowRun, error) {
		m.mu.Lock()
		if _, exists := m.runs[options.ID]; exists {
			m.mu.Unlock()
			return nil, serviceerror.NewWorkflowExecutionAlreadyStarted("exists", "", "")
		}
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestWorkflowEnvironment()
		env.SetStartWorkflowOptions(options)
		env.SetTestTimeout(10 * time.Second)
		// External MCP updates arrive outside the virtual scheduler.
		// Keep the wall-clock test bound, without an artificial virtual run deadline.
		env.SetWorkflowRunTimeout(0)
		coordination.Register(env, m.remote, nil)
		if runtime, ok := m.remote.(coordination.SandboxRuntime); ok {
			coordination.RegisterSandbox(env, runtime, m.remote)
		}
		r := &memoryRun{env: env, done: make(chan struct{})}
		env.OnUpsertMemo(mock.Anything).Run(func(args mock.Arguments) {
			memo := &commonpb.Memo{Fields: map[string]*commonpb.Payload{}}
			for key, value := range args.Get(0).(map[string]any) {
				payload, err := converter.GetDefaultDataConverter().ToPayload(value)
				require.NoError(t, err)
				memo.Fields[key] = payload
			}
			m.mu.Lock()
			r.memo = memo
			m.mu.Unlock()
		}).Return(nil)

		m.runs[options.ID] = r
		m.mu.Unlock()
		ready := make(chan struct{})
		env.RegisterDelayedCallback(func() { close(ready) }, time.Nanosecond)
		go func() { defer close(r.done); env.ExecuteWorkflow(name, args...) }()
		select {
		case <-ready:
		case <-r.done:
		}
		return r, nil
	})
	query := func(_ context.Context, id, _ string, query string, args ...any) (converter.EncodedValue, error) {
		m.mu.Lock()
		r := m.runs[id]
		m.mu.Unlock()
		if r == nil {
			return nil, serviceerror.NewNotFound("missing")
		}
		type answer struct {
			value converter.EncodedValue
			err   error
		}
		replies := make(chan answer, 1)
		r.env.RegisterDelayedCallback(func() { value, err := r.env.QueryWorkflow(query, args...); replies <- answer{value: value, err: err} }, 0)
		select {
		case reply := <-replies:
			return reply.value, reply.err
		case <-r.done:
			return r.env.QueryWorkflow(query, args...)
		}
	}
	m.client.On("QueryWorkflow", mock.Anything, mock.Anything, "", "work_item").Return(query)
	m.client.On("QueryWorkflow", mock.Anything, mock.Anything, "", "sandbox_binding", mock.Anything).Return(query)
	m.client.On("QueryWorkflow", mock.Anything, mock.Anything, "", "expert_response", mock.Anything, mock.Anything).Return(query)
	m.client.On("SignalWorkflow", mock.Anything, mock.Anything, "", mock.Anything, mock.Anything).Return(func(_ context.Context, id, _ string, name string, arg any) error {
		m.mu.Lock()
		r := m.runs[id]
		m.mu.Unlock()
		if r == nil {
			return serviceerror.NewNotFound("missing")
		}
		r.env.SignalWorkflow(name, arg)
		return nil
	})
	m.client.On("UpdateWorkflow", mock.Anything, mock.Anything).Return(func(_ context.Context, o client.UpdateWorkflowOptions) (client.WorkflowUpdateHandle, error) {
		m.mu.Lock()
		r := m.runs[o.WorkflowID]
		m.mu.Unlock()
		if r == nil {
			return nil, serviceerror.NewNotFound("missing")
		}
		u := &memoryUpdate{done: make(chan struct{})}
		r.env.UpdateWorkflow(o.UpdateName, o.UpdateID, u, o.Args...)
		return u, nil
	})
	m.client.On("ListWorkflow", mock.Anything, mock.Anything).Return(func(_ context.Context, o *workflowservice.ListWorkflowExecutionsRequest) (*workflowservice.ListWorkflowExecutionsResponse, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		result := &workflowservice.ListWorkflowExecutionsResponse{}
		for id := range m.runs {
			if len(id) >= len("briquettes-work-item-") && id[:len("briquettes-work-item-")] == "briquettes-work-item-" {
				result.Executions = append(result.Executions, &workflowpb.WorkflowExecutionInfo{Execution: &commonpb.WorkflowExecution{WorkflowId: id}, Memo: m.runs[id].memo})
			}
		}
		return result, nil
	})
	t.Cleanup(func() {
		m.mu.Lock()
		runs := make([]*memoryRun, 0, len(m.runs))
		for _, r := range m.runs {
			runs = append(runs, r)
		}
		m.mu.Unlock()
		for _, r := range runs {
			select {
			case <-r.done:
				continue
			default:
				r.env.CancelWorkflow()
			}
			select {
			case <-r.done:
			case <-time.After(time.Second):
				require.Fail(t, "workflow did not stop")
			}
		}
	})
	return m
}
