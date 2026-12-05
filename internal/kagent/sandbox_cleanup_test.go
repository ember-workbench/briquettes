package kagent

import (
	"context"
	"testing"
	"time"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSandboxDeletionRequiresConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		box      *apiv1.Sandbox
		err      error
		wantCode codes.Code
		retry    bool
	}{
		{name: "deleted", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE}},
		{name: "absent", err: status.Error(codes.NotFound, "absent")},
		{name: "pending", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETING, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_DELETE}, wantCode: codes.Unavailable, retry: true},
		{name: "uncertain", wantCode: codes.Unavailable, retry: true},
		{name: "still active", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_READY}, wantCode: codes.Unavailable, retry: true},
		{name: "operation pending", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_DELETE}, wantCode: codes.Unavailable, retry: true},
		{name: "wrong identity", box: &apiv1.Sandbox{Id: "other", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED}, wantCode: codes.Unknown},
		{name: "conflict", err: status.Error(codes.Aborted, "active operation"), wantCode: codes.Aborted, retry: true},
		{name: "outage", err: status.Error(codes.Unavailable, "lost"), wantCode: codes.Unavailable, retry: true},
		{name: "permanent", err: status.Error(codes.PermissionDenied, "denied"), wantCode: codes.PermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &controlServer{deleteSandbox: func(ctx context.Context, r *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
				require.Equal(t, "sandbox-one", r.SandboxId)
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.Greater(t, time.Until(deadline), 55*time.Second)
				return &apiv1.DeleteSandboxResponse{Sandbox: tc.box}, tc.err
			}}
			c := controlClient(t, s)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			err := c.Delete(ctx, "sandbox-one")
			require.Equal(t, tc.wantCode, status.Code(err))
			if err != nil {
				require.Equal(t, tc.retry, RetryableLifecycle(err))
			}
		})
	}
}

func TestSandboxDeletionHonorsCancellation(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	s := &controlServer{deleteSandbox: func(ctx context.Context, _ *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	c := controlClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Delete(ctx, "sandbox-one") }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("deletion did not reach provider")
	}
	cancel()
	require.Equal(t, codes.Canceled, status.Code(<-result))
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("provider did not receive cancellation")
	}
}
