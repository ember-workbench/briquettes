package kagent

import (
	"context"
	"fmt"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Delete performs one idempotent deletion attempt, honoring the caller's context.
// Nil means confirmed absence or a completed provider deletion. Accepted, pending,
// and uncertain responses remain retryable; the caller owns the retry budget.
func (c *Client) Delete(ctx context.Context, id string) error {
	response, err := c.api.Sandbox.DeleteSandbox(ctx, &apiv1.DeleteSandboxRequest{SandboxId: id})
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
