package schedulerhistory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/orchestrator"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	service "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	HistoryConcurrencyLimit = 16
	DiscoveryInterval       = 30 * time.Second
	CollectionPollInterval  = 250 * time.Millisecond
	CollectionRetryInterval = time.Second
	ProviderRequestTimeout  = 30 * time.Second
	ProviderPageSize        = 100
	ProviderResponseLimit   = 32 << 20
	providerEventMediaType  = "application/x-protobuf"
)

type Provider interface {
	ListWorkflowExecutions(context.Context, *service.ListWorkflowExecutionsRequest, ...grpc.CallOption) (*service.ListWorkflowExecutionsResponse, error)
	GetWorkflowExecutionHistory(context.Context, *service.GetWorkflowExecutionHistoryRequest, ...grpc.CallOption) (*service.GetWorkflowExecutionHistoryResponse, error)
	DescribeWorkflowExecution(context.Context, *service.DescribeWorkflowExecutionRequest, ...grpc.CallOption) (*service.DescribeWorkflowExecutionResponse, error)
}
type CollectionRepository interface {
	CaptureStart(context.Context) (time.Time, error)
	TrackExecution(context.Context, history.Execution) error
	Collections(context.Context, []string, int) ([]history.CollectionCheckpoint, error)
	CommitCollection(context.Context, int64, history.CollectionCheckpoint, []history.Record) error
}
type ArtifactWriter interface {
	Put(context.Context, string, string, io.Reader) (artifact.Ref, error)
}

type Collector struct {
	provider   Provider
	repository CollectionRepository
	bodies     ArtifactWriter
	namespace  string
	permits    chan struct{}
}

func NewCollector(provider Provider, repository CollectionRepository, bodies ArtifactWriter, namespace string) (*Collector, error) {
	if namespace == "" || len(namespace) > history.ProviderReferenceLimit {
		return nil, fmt.Errorf("history collector requires a valid namespace")
	}
	return &Collector{
		provider:   provider,
		repository: repository,
		bodies:     bodies,
		namespace:  namespace,
		permits:    make(chan struct{}, HistoryConcurrencyLimit),
	}, nil
}

// Run owns discovery and at most sixteen collection goroutines. Cancellation
// reaches every RPC and all owned goroutines join before the caller closes SQL.
func (c *Collector) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	var group sync.WaitGroup
	group.Add(1)
	go func() { defer group.Done(); c.discoveryLoop(ctx) }()
	defer func() { cancel(); group.Wait() }()
	ticker := time.NewTicker(CollectionPollInterval)
	defer ticker.Stop()
	completed := make(chan string, HistoryConcurrencyLimit)
	active := make(map[string]struct{})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case id := <-completed:
			delete(active, id)
		case <-ticker.C:
			if len(active) == HistoryConcurrencyLimit {
				continue
			}
			excluded := make([]string, 0, len(active))
			for id := range active {
				excluded = append(excluded, id)
			}
			checkpoints, err := c.repository.Collections(ctx, excluded, HistoryConcurrencyLimit-len(active))
			if err != nil {
				slog.WarnContext(ctx, "history collection queue unavailable", "error", err)
				continue
			}
			for _, checkpoint := range checkpoints {
				active[checkpoint.ExecutionID] = struct{}{}
				group.Add(1)
				go func(checkpoint history.CollectionCheckpoint) {
					defer group.Done()
					if err := c.collect(ctx, checkpoint); err != nil && ctx.Err() == nil {
						slog.WarnContext(ctx, "execution history collection deferred", "job_id", checkpoint.JobID, "execution_id", checkpoint.ExecutionID, "error", err)
						_ = pause(ctx, CollectionRetryInterval)
					}
					completed <- checkpoint.ExecutionID
				}(checkpoint)
			}
		}
	}
}

func (c *Collector) discoveryLoop(ctx context.Context) {
	var start time.Time
	for ctx.Err() == nil {
		if start.IsZero() {
			value, err := c.repository.CaptureStart(ctx)
			if err != nil {
				slog.WarnContext(ctx, "history capture start unavailable", "error", err)
				_ = pause(ctx, CollectionRetryInterval)
				continue
			}
			start = value
		}
		if err := c.discover(ctx, start); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "execution history discovery deferred", "error", err)
		}
		if pause(ctx, DiscoveryInterval) != nil {
			return
		}
	}
}

func (c *Collector) discover(ctx context.Context, start time.Time) error {
	// CloseTime includes executions open at enablement that finish before the
	// first eventually-consistent visibility scan observes them.
	query := fmt.Sprintf("WorkflowType = '%s' AND (StartTime >= '%s' OR CloseTime >= '%s' OR ExecutionStatus = 'Running')", orchestrator.WorkflowName, start.UTC().Format(time.RFC3339Nano), start.UTC().Format(time.RFC3339Nano))
	var token []byte
	for {
		response, err := providerRequest(ctx, c, func(ctx context.Context) (*service.ListWorkflowExecutionsResponse, error) {
			return c.provider.ListWorkflowExecutions(ctx, &service.ListWorkflowExecutionsRequest{
				Namespace:     c.namespace,
				Query:         query,
				PageSize:      ProviderPageSize,
				NextPageToken: token,
			}, grpc.MaxCallRecvMsgSize(ProviderResponseLimit))
		})
		if err != nil {
			return err
		}
		for _, info := range response.Executions {
			ref := info.GetExecution()
			if !execution.ValidID(ref.GetWorkflowId()) || ref.GetRunId() == "" {
				slog.WarnContext(ctx, "ignoring unsupported factory execution identity")
				continue
			}
			execution := history.Execution{
				ID:               history.ExecutionID(c.namespace, ref.WorkflowId, ref.RunId),
				JobID:            ref.WorkflowId,
				Provider:         history.ProviderReference{Namespace: c.namespace, WorkflowID: ref.WorkflowId, RunID: ref.RunId},
				State:            history.StateUnknown,
				StartedAt:        providerTime(info.StartTime),
				CollectionStatus: history.CollectionCollecting,
			}
			if err := c.repository.TrackExecution(ctx, execution); err != nil {
				return err
			}
		}
		if len(response.NextPageToken) == 0 {
			return nil
		}
		if bytes.Equal(token, response.NextPageToken) {
			return fmt.Errorf("provider visibility pagination did not advance")
		}
		token = response.NextPageToken
	}
}

func (c *Collector) collect(ctx context.Context, checkpoint history.CollectionCheckpoint) error {
	expected := checkpoint.LastEventID
	response, err := providerRequest(ctx, c, func(ctx context.Context) (*service.GetWorkflowExecutionHistoryResponse, error) {
		return c.provider.GetWorkflowExecutionHistory(ctx, &service.GetWorkflowExecutionHistoryRequest{
			Namespace:              checkpoint.Namespace,
			Execution:              &commonpb.WorkflowExecution{WorkflowId: checkpoint.JobID, RunId: checkpoint.RunID},
			MaximumPageSize:        ProviderPageSize,
			NextPageToken:          checkpoint.NextPage,
			WaitNewEvent:           true,
			HistoryEventFilterType: enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT,
		}, grpc.MaxCallRecvMsgSize(ProviderResponseLimit))
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		checkpoint.Diagnostic = err.Error()
		switch status.Code(err) {
		case codes.NotFound:
			checkpoint.Status = history.CollectionUnavailable
		case codes.InvalidArgument:
			if len(checkpoint.NextPage) > 0 {
				checkpoint.NextPage = nil
			}
		case codes.DeadlineExceeded:
			checkpoint.Diagnostic = ""
		}
		if errors.Is(err, context.DeadlineExceeded) {
			checkpoint.Diagnostic = ""
		}
		if saveErr := c.repository.CommitCollection(ctx, expected, checkpoint, nil); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		if checkpoint.Diagnostic != "" {
			return err
		}
		return nil
	}
	events, err := historyEvents(response)
	if err != nil {
		return c.collectionError(ctx, expected, checkpoint, nil, err)
	}
	checkpoint.Diagnostic = ""
	batch := make([]history.Record, 0, min(len(events), history.BatchRecordLimit))
	var batchSize int64
	closed := false
	for _, event := range events {
		if event == nil || event.EventId < firstHistoryEventID {
			return c.collectionError(ctx, expected, checkpoint, batch, fmt.Errorf("invalid provider event identity"))
		}
		if terminal(event.EventType) {
			closed = true
		}
		if event.EventId <= checkpoint.LastEventID {
			continue
		}
		if event.EventId != checkpoint.LastEventID+1 {
			return c.collectionError(ctx, expected, checkpoint, batch, fmt.Errorf("provider history gap after event %d", checkpoint.LastEventID))
		}
		record, err := c.source(ctx, checkpoint, event)
		if err != nil {
			return c.collectionError(ctx, expected, checkpoint, batch, err)
		}
		cost, err := record.TransportSize()
		if err != nil {
			return err
		}
		if len(batch) == history.BatchRecordLimit || batchSize+cost > history.BatchBodyLimit {
			if err := c.repository.CommitCollection(ctx, expected, checkpoint, batch); err != nil {
				return err
			}
			expected = checkpoint.LastEventID
			batch = batch[:0]
			batchSize = 0
		}
		batch = append(batch, record)
		batchSize += cost
		checkpoint.LastEventID = event.EventId
	}
	checkpoint.NextPage = response.NextPageToken
	if closed && len(checkpoint.NextPage) == 0 {
		checkpoint.Status = history.CollectionComplete
	}
	if err := c.snapshot(ctx, &checkpoint); err != nil {
		checkpoint.Diagnostic = "pending activity snapshot unavailable: " + err.Error()
	}
	return c.repository.CommitCollection(ctx, expected, checkpoint, batch)
}

func (c *Collector) collectionError(ctx context.Context, expected int64, checkpoint history.CollectionCheckpoint, records []history.Record, cause error) error {
	checkpoint.Diagnostic = cause.Error()
	return errors.Join(cause, c.repository.CommitCollection(ctx, expected, checkpoint, records))
}

func (c *Collector) source(ctx context.Context, checkpoint history.CollectionCheckpoint, event *historypb.HistoryEvent) (history.Record, error) {
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(event)
	if err != nil {
		return history.Record{}, err
	}
	body := history.InlineBody(data)
	if int64(len(data)) > history.InlineBodyLimit {
		if c.bodies == nil {
			return history.Record{}, fmt.Errorf("history artifact store unavailable")
		}
		ref, err := c.bodies.Put(ctx, checkpoint.JobID, providerEventMediaType, bytes.NewReader(data))
		if err != nil {
			return history.Record{}, err
		}
		body = history.Body{Artifact: &ref, Size: int64(len(data))}
	}
	return history.Record{
		EnvelopeVersion: history.EnvelopeVersion,
		Correlation:     history.Correlation{JobID: checkpoint.JobID, ExecutionID: checkpoint.ExecutionID},
		ID:              history.SchedulerRecordID(checkpoint.Namespace, checkpoint.JobID, checkpoint.RunID, event.EventId),
		Source:          history.SourceScheduler,
		Format:          SourceFormat,
		FormatVersion:   SourceVersion,
		CapturedAt:      time.Now().UTC(),
		Sequence:        event.EventId,
		Provider: &history.ProviderReference{
			Namespace:  checkpoint.Namespace,
			WorkflowID: checkpoint.JobID,
			RunID:      checkpoint.RunID,
			EventID:    event.EventId,
		},
		Body: body,
	}, nil
}

func historyEvents(response *service.GetWorkflowExecutionHistoryResponse) ([]*historypb.HistoryEvent, error) {
	if response.History != nil {
		return response.History.Events, nil
	}
	var events []*historypb.HistoryEvent
	for _, blob := range response.RawHistory {
		var history historypb.History
		var err error
		switch blob.EncodingType {
		case enumspb.ENCODING_TYPE_PROTO3:
			err = proto.Unmarshal(blob.Data, &history)
		case enumspb.ENCODING_TYPE_JSON:
			err = protojson.Unmarshal(blob.Data, &history)
		default:
			return nil, fmt.Errorf("unsupported provider history encoding %s", blob.EncodingType)
		}
		if err != nil {
			return nil, fmt.Errorf("decode provider history batch: %w", err)
		}
		events = append(events, history.Events...)
	}
	return events, nil
}

func terminal(event enumspb.EventType) bool {
	return event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED || event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED || event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED || event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT || event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED || event == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW
}

func providerRequest[T any](ctx context.Context, c *Collector, call func(context.Context) (T, error)) (T, error) {
	var zero T
	ctx, cancel := context.WithTimeout(ctx, ProviderRequestTimeout)
	defer cancel()
	select {
	case c.permits <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	defer func() { <-c.permits }()
	return call(ctx)
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
