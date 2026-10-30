package temporal

import (
	"context"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	service "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/ember-workbench/briquettes/internal/events"
)

func (c *Collector) snapshot(ctx context.Context, checkpoint *events.CollectionCheckpoint) error {
	response, err := providerRequest(ctx, c, func(ctx context.Context) (*service.DescribeWorkflowExecutionResponse, error) {
		return c.provider.DescribeWorkflowExecution(ctx, &service.DescribeWorkflowExecutionRequest{Namespace: checkpoint.Namespace, Execution: &commonpb.WorkflowExecution{WorkflowId: checkpoint.ExecutionID, RunId: checkpoint.TemporalRunID}}, grpc.MaxCallRecvMsgSize(ProviderResponseLimit))
	})
	if err != nil {
		return err
	}
	observedAt := time.Now().UTC()
	snapshots := make([]events.ActivitySnapshot, 0, len(response.PendingActivities))
	for _, pending := range response.PendingActivities {
		item := events.ActivitySnapshot{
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
		checkpoint.Status = events.CollectionComplete
	}
	return nil
}
