// Package kagent manages sandbox runtimes and executes guest tools.
package kagent

import (
	"context"
	"fmt"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
)

// Runtime manages provider sandboxes and checkout preparation.
type Runtime struct {
	namespace string
	api       *client.SandboxClient
}

// NewRuntime borrows the sandbox client for operations in namespace.
func NewRuntime(namespace string, api *client.SandboxClient) *Runtime {
	return &Runtime{namespace: namespace, api: api}
}

const sandboxLifetime = 24 * time.Hour

// RetryableLifecycle reports only transient errors for idempotent lifecycle mutations.
func (c *Runtime) RetryableLifecycle(err error) bool {
	return provider.Transient(err)
}

func sandboxValue(s *apiv1.Sandbox) (sandboxes.RuntimeSandbox, error) {
	if s == nil || s.Id == "" || s.ExpiresAt == nil || !s.ExpiresAt.IsValid() {
		return sandboxes.RuntimeSandbox{}, fmt.Errorf("invalid sandbox response")
	}
	state := sandboxes.RuntimeFailed
	switch s.State {
	case apiv1.RuntimeState_RUNTIME_STATE_CREATING:
		state = sandboxes.RuntimePreparing
	case apiv1.RuntimeState_RUNTIME_STATE_READY:
		state = sandboxes.RuntimeReady
	}
	operation := ""
	if s.Operation != apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE {
		operation = sandboxes.OperationPending
	}
	return sandboxes.RuntimeSandbox{ID: sandboxes.ProviderID(s.Id), State: state, Operation: operation, ExpiresAt: s.ExpiresAt.AsTime()}, nil
}

// Create performs one idempotent sandbox creation attempt. The caller owns retries.
func (c *Runtime) Create(ctx context.Context, r sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
	v, err := c.api.CreateSandbox(ctx, &apiv1.CreateSandboxRequest{
		RequestId:       r.RequestID,
		SandboxTemplate: &apiv1.ResourceReference{Namespace: c.namespace, Name: r.Template},
		Ttl:             durationpb.New(sandboxLifetime),
	})
	if err != nil {
		return sandboxes.RuntimeSandbox{}, err
	}
	return sandboxValue(v.GetSandbox())
}

// Get reads live sandbox state without advancing a pending lifecycle operation.
func (c *Runtime) Get(ctx context.Context, id string) (sandboxes.RuntimeSandbox, error) {
	v, err := c.api.GetSandbox(ctx, &apiv1.GetSandboxRequest{SandboxId: id})
	if err != nil {
		return sandboxes.RuntimeSandbox{}, err
	}
	return sandboxValue(v.GetSandbox())
}
func processValue(p *guestpb.Process) (sandboxes.Process, error) {
	if p == nil || p.ProcessId == "" {
		return sandboxes.Process{}, fmt.Errorf("invalid process response")
	}
	r := sandboxes.Process{ID: p.ProcessId, State: sandboxes.ProcessRunning}
	if p.State == guestpb.ProcessState_PROCESS_STATE_EXITED {
		r.State = sandboxes.ProcessExited
		v := p.ExitCode
		r.ExitCode = &v
	} else if p.State != guestpb.ProcessState_PROCESS_STATE_RUNNING {
		return r, fmt.Errorf("unknown process state")
	}
	return r, nil
}

// StartProcess starts once; a failed response can leave a running command.
func (c *Runtime) StartProcess(ctx context.Context, id string, r sandboxes.StartRequest) (sandboxes.Process, error) {
	v, err := c.api.StartProcess(ctx, id, &guestpb.StartProcessRequest{Command: r.Command, Cwd: r.CWD, Env: r.Env})
	if err != nil {
		return sandboxes.Process{}, err
	}
	return processValue(v)
}

// ObserveProcess follows output to exit without retaining command output in memory.
// Reconnecting observes the same process; it never starts or restarts it.
func (c *Runtime) ObserveProcess(ctx context.Context, id, process string) (sandboxes.Process, error) {
	result := sandboxes.Process{ID: process, State: sandboxes.ProcessRunning}
	err := c.api.ReadProcessOutput(ctx, id, &guestpb.StreamProcessOutputRequest{ProcessId: process, Follow: true}, func(p *guestpb.ProcessOutput) error {
		if v, ok := p.Output.(*guestpb.ProcessOutput_Exit); ok {
			exit := v.Exit.GetExitCode()
			result.ExitCode = &exit
			result.State = sandboxes.ProcessExited
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	if result.ExitCode == nil {
		return result, fmt.Errorf("process stream ended without exit")
	}
	return result, nil
}

// Delete performs one idempotent deletion attempt, honoring the caller's context.
// Nil means confirmed absence or a completed provider deletion. Accepted, pending,
// and uncertain responses remain retryable; the caller owns the retry budget.
func (c *Runtime) Delete(ctx context.Context, id string) error {
	response, err := c.api.DeleteSandbox(ctx, &apiv1.DeleteSandboxRequest{SandboxId: id})
	if status.Code(err) == codes.NotFound {
		return nil
	}
	if err != nil {
		return err
	}
	box := response.GetSandbox()
	if box != nil && box.Id != id {
		return fmt.Errorf("invalid sandbox deletion response identity")
	}
	if box != nil && box.State == apiv1.RuntimeState_RUNTIME_STATE_DELETED && box.Operation == apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE {
		return nil
	}
	return status.Error(codes.Unavailable, "sandbox deletion is not yet confirmed")
}
