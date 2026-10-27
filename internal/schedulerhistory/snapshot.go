package schedulerhistory

import (
	"context"
	"time"

	"github.com/ember-workbench/briquettes/internal/history"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	service "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
)

func (c *Collector) snapshot(ctx context.Context, checkpoint *history.CollectionCheckpoint) error {
	response, err := providerRequest(ctx, c, func(ctx context.Context) (*service.DescribeWorkflowExecutionResponse, error) {
		return c.provider.DescribeWorkflowExecution(ctx, &service.DescribeWorkflowExecutionRequest{Namespace: checkpoint.Namespace, Execution: &commonpb.WorkflowExecution{WorkflowId: checkpoint.RunID, RunId: checkpoint.ProviderRunID}}, grpc.MaxCallRecvMsgSize(ProviderResponseLimit))
	})
	if err != nil {
		return err
	}
	observedAt := time.Now().UTC()
	snapshots := make([]history.ActivitySnapshot, 0, len(response.PendingActivities))
	for _, pending := range response.PendingActivities {
		item := history.ActivitySnapshot{
			ActivityID:      pending.GetActivityId(),
			ActivityType:    pending.GetActivityType().GetName(),
			State:           pending.GetState().String(),
			Attempt:         int(pending.GetAttempt()),
			ObservedAt:      observedAt,
			LastHeartbeatAt: providerTime(pending.LastHeartbeatTime),
		}
		if pending.LastFailure != nil {
			failure, err := protojson.Marshal(pending.LastFailure)
			if err != nil {
				return err
			}
			item.LastFailure = failure
		}
		snapshots = append(snapshots, item)
	}
	checkpoint.PendingActivities = snapshots
	state := response.GetWorkflowExecutionInfo().GetStatus()
	length := response.GetWorkflowExecutionInfo().GetHistoryLength()
	if len(checkpoint.NextPage) == 0 && length > 0 && checkpoint.LastEventID >= length && state != enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED && state != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
		checkpoint.Status = history.CollectionComplete
	}
	return nil
}
