package kagent

import (
	"context"
	"fmt"
	"io"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
)

const sandboxLifetime = 24 * time.Hour

// RetryableLifecycle reports only transient errors for idempotent lifecycle mutations.
func RetryableLifecycle(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Aborted:
		return true
	}
	return false
}
func sandboxValue(s *apiv1.Sandbox) (sandboxes.RuntimeSandbox, error) {
	if s == nil || s.Id == "" || s.ExpiresAt == nil || !s.ExpiresAt.IsValid() {
		return sandboxes.RuntimeSandbox{}, fmt.Errorf("invalid sandbox response")
	}
	state := sandboxes.RuntimeFailed
	switch s.State {
	case apiv1.RuntimeState_RUNTIME_STATE_CREATING:
		state = sandboxes.StatusPreparing
	case apiv1.RuntimeState_RUNTIME_STATE_READY:
		state = sandboxes.RuntimeReady
	}
	operation := ""
	if s.Operation != apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE {
		operation = sandboxes.OperationPending
	}
	return sandboxes.RuntimeSandbox{ID: s.Id, State: state, Operation: operation, ExpiresAt: s.ExpiresAt.AsTime()}, nil
}

// Create performs one idempotent sandbox creation attempt. The caller owns retries.
func (c *Client) Create(ctx context.Context, r sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
	v, err := c.api.Sandbox.CreateSandbox(ctx, &apiv1.CreateSandboxRequest{
		RequestId:       r.RequestID,
		SandboxTemplate: &apiv1.ResourceReference{Namespace: r.Namespace, Name: r.Template},
		Ttl:             durationpb.New(sandboxLifetime),
	})
	if err != nil {
		return sandboxes.RuntimeSandbox{}, err
	}
	return sandboxValue(v.GetSandbox())
}

// Get reads live sandbox state without advancing a pending lifecycle operation.
func (c *Client) Get(ctx context.Context, id string) (sandboxes.RuntimeSandbox, error) {
	v, err := c.api.Sandbox.GetSandbox(ctx, &apiv1.GetSandboxRequest{SandboxId: id})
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
func (c *Client) StartProcess(ctx context.Context, id string, r sandboxes.StartRequest) (sandboxes.Process, error) {
	v, err := c.api.Sandbox.StartProcess(ctx, id, &guestpb.StartProcessRequest{Command: r.Command, Cwd: r.CWD, Env: r.Env})
	if err != nil {
		return sandboxes.Process{}, err
	}
	return processValue(v)
}

// ObserveProcess follows output to exit without retaining command output in memory.
// Reconnecting observes the same process; it never starts or restarts it.
func (c *Client) ObserveProcess(ctx context.Context, id, process string) (sandboxes.Process, error) {
	result := sandboxes.Process{ID: process, State: sandboxes.ProcessRunning}
	err := c.api.Sandbox.ReadProcessOutput(ctx, id, &guestpb.StreamProcessOutputRequest{ProcessId: process, Follow: true}, func(p *guestpb.ProcessOutput) error {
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

// ReadFile streams file bytes to out. The caller owns bounds and writer lifetime.
func (c *Client) ReadFile(ctx context.Context, id, path string, out io.Writer) error {
	return c.api.Sandbox.ReadFile(ctx, id, path, out)
}

// WriteFile replaces a file. An interrupted transfer may leave partial content.
func (c *Client) WriteFile(ctx context.Context, id, path string, mode uint32, in io.Reader) (int64, error) {
	v, err := c.api.Sandbox.WriteFile(ctx, id, path, mode, in)
	if err != nil {
		return 0, err
	}
	return v.GetBytesWritten(), nil
}
