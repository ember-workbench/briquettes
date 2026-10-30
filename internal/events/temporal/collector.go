package temporal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	service "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/ember-workbench/briquettes/internal/artifact"
	eventmodel "github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	// HistoryConcurrencyLimit bounds concurrent Temporal history collection calls.
	HistoryConcurrencyLimit = 16
	// DiscoveryInterval sets the delay between Temporal execution discovery scans.
	DiscoveryInterval = 30 * time.Second
	// CollectionPollInterval sets the delay before polling a still-running Temporal instance again.
	CollectionPollInterval = 250 * time.Millisecond
	// CollectionRetryInterval sets the delay before retrying a failed Temporal collection call.
	CollectionRetryInterval = time.Second
	// ProviderRequestTimeout bounds one Temporal provider request.
	ProviderRequestTimeout = 30 * time.Second
	// ProviderPageSize bounds the requested Temporal history page size.
	ProviderPageSize = 100
	// ProviderResponseLimit bounds retained bytes for one provider history response.
	ProviderResponseLimit  = 32 << 20
	providerEventMediaType = "application/x-protobuf"
)

// Provider supplies Temporal discovery and history pages without owning the client connection.
type Provider interface {
	ListWorkflowExecutions(context.Context, *service.ListWorkflowExecutionsRequest, ...grpc.CallOption) (*service.ListWorkflowExecutionsResponse, error)
	GetWorkflowExecutionHistory(context.Context, *service.GetWorkflowExecutionHistoryRequest, ...grpc.CallOption) (*service.GetWorkflowExecutionHistoryResponse, error)
	DescribeWorkflowExecution(context.Context, *service.DescribeWorkflowExecutionRequest, ...grpc.CallOption) (*service.DescribeWorkflowExecutionResponse, error)
}

// CollectionRepository persists discovery and atomically advances collected history checkpoints.
type CollectionRepository interface {
	CaptureStart(context.Context) (time.Time, error)
	TrackExecution(context.Context, eventmodel.TemporalExecution) error
	Collections(context.Context, []string, int) ([]eventmodel.CollectionCheckpoint, error)
	CommitCollection(context.Context, int64, eventmodel.CollectionCheckpoint, []eventmodel.Record) error
}

// ArtifactWriter stores oversized provider originals as immutable artifact bytes.
type ArtifactWriter interface {
	Put(context.Context, string, string, io.Reader) (artifact.Ref, error)
}

// Collector owns bounded Temporal discovery and history collection under the API lifecycle.
type Collector struct {
	provider   Provider
	repository CollectionRepository
	bodies     ArtifactWriter
	namespace  string
	permits    chan struct{}
}

// NewCollector binds caller-owned provider, persistence, artifact and namespace dependencies.
func NewCollector(provider Provider, repository CollectionRepository, bodies ArtifactWriter, namespace string) (*Collector, error) {
	if namespace == "" || len(namespace) > eventmodel.ProviderReferenceLimit {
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
				active[checkpoint.TemporalExecutionID] = struct{}{}
				group.Add(1)
				go func(checkpoint eventmodel.CollectionCheckpoint) {
					defer group.Done()
					if err := c.collect(ctx, checkpoint); err != nil && ctx.Err() == nil {
						slog.WarnContext(ctx, "execution history collection deferred", "execution_id", checkpoint.ExecutionID, "temporal_execution_id", checkpoint.TemporalExecutionID, "error", err)
						_ = pause(ctx, CollectionRetryInterval)
					}
					completed <- checkpoint.TemporalExecutionID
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
	query := fmt.Sprintf("WorkflowType = '%s' AND StartTime >= '%s'", orchestrator.WorkflowName, start.UTC().Format(time.RFC3339Nano))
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
			if !stepcontract.ValidID(ref.GetWorkflowId()) || ref.GetRunId() == "" {
				slog.WarnContext(ctx, "ignoring unsupported factory execution identity")
				continue
			}
			execution := eventmodel.TemporalExecution{
				ID:               eventmodel.TemporalExecutionID(c.namespace, ref.WorkflowId, ref.RunId),
				ExecutionID:      ref.WorkflowId,
				Temporal:         eventmodel.TemporalReference{Namespace: c.namespace, WorkflowID: ref.WorkflowId, RunID: ref.RunId},
				State:            eventmodel.StateUnknown,
				StartedAt:        providerTime(info.StartTime),
				CollectionStatus: eventmodel.CollectionCollecting,
			}
			if err := c.repository.TrackExecution(ctx, execution); err != nil {
				if errors.Is(err, eventmodel.ErrNotFound) {
					continue
				}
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

func (c *Collector) collect(ctx context.Context, checkpoint eventmodel.CollectionCheckpoint) error {
	expected := checkpoint.LastEventID
	response, err := providerRequest(ctx, c, func(ctx context.Context) (*service.GetWorkflowExecutionHistoryResponse, error) {
		return c.provider.GetWorkflowExecutionHistory(ctx, &service.GetWorkflowExecutionHistoryRequest{
			Namespace:              checkpoint.Namespace,
			Execution:              &commonpb.WorkflowExecution{WorkflowId: checkpoint.ExecutionID, RunId: checkpoint.TemporalRunID},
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
			checkpoint.Status = eventmodel.CollectionUnavailable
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
	eventBatch, err := historyEvents(response)
	if err != nil {
		return c.collectionError(ctx, expected, checkpoint, nil, err)
	}
	checkpoint.Diagnostic = ""
	batch := make([]eventmodel.Record, 0, min(len(eventBatch), eventmodel.BatchRecordLimit))
	var batchSize int64
	closed := false
	for _, event := range eventBatch {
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
		if len(batch) == eventmodel.BatchRecordLimit || batchSize+cost > eventmodel.BatchBodyLimit {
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
		checkpoint.Status = eventmodel.CollectionComplete
	}
	if err := c.snapshot(ctx, &checkpoint); err != nil {
		checkpoint.Diagnostic = "pending activity snapshot unavailable: " + err.Error()
	}
	return c.repository.CommitCollection(ctx, expected, checkpoint, batch)
}

func (c *Collector) collectionError(ctx context.Context, expected int64, checkpoint eventmodel.CollectionCheckpoint, records []eventmodel.Record, cause error) error {
	checkpoint.Diagnostic = cause.Error()
	return errors.Join(cause, c.repository.CommitCollection(ctx, expected, checkpoint, records))
}

func (c *Collector) source(ctx context.Context, checkpoint eventmodel.CollectionCheckpoint, event *historypb.HistoryEvent) (eventmodel.Record, error) {
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(event)
	if err != nil {
		return eventmodel.Record{}, err
	}
	body := eventmodel.InlineBody(data)
	if int64(len(data)) > eventmodel.InlineBodyLimit {
		if c.bodies == nil {
			return eventmodel.Record{}, fmt.Errorf("history artifact store unavailable")
		}
		ref, err := c.bodies.Put(ctx, checkpoint.ExecutionID, providerEventMediaType, bytes.NewReader(data))
		if err != nil {
			return eventmodel.Record{}, err
		}
		body = eventmodel.Body{Artifact: &ref, Size: int64(len(data))}
	}
	return eventmodel.Record{
		EnvelopeVersion: eventmodel.EnvelopeVersion,
		ExecutionID:     checkpoint.ExecutionID, TemporalExecutionID: checkpoint.TemporalExecutionID,
		ID:            eventmodel.TemporalRecordID(checkpoint.Namespace, checkpoint.ExecutionID, checkpoint.TemporalRunID, event.EventId),
		Source:        eventmodel.SourceTemporal,
		Format:        SourceFormat,
		FormatVersion: SourceVersion,
		CapturedAt:    time.Now().UTC(),
		Sequence:      event.EventId,
		Temporal: &eventmodel.TemporalReference{
			Namespace:  checkpoint.Namespace,
			WorkflowID: checkpoint.ExecutionID,
			RunID:      checkpoint.TemporalRunID,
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
