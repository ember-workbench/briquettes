package temporal

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	workflowpb "go.temporal.io/api/workflow/v1"
	service "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/events"
)

type providerStub struct {
	describe func(context.Context, *service.DescribeWorkflowExecutionRequest) (*service.DescribeWorkflowExecutionResponse, error)
	list     func(context.Context, *service.ListWorkflowExecutionsRequest) (*service.ListWorkflowExecutionsResponse, error)
	get      func(context.Context, *service.GetWorkflowExecutionHistoryRequest) (*service.GetWorkflowExecutionHistoryResponse, error)
}

func (p providerStub) ListWorkflowExecutions(ctx context.Context, r *service.ListWorkflowExecutionsRequest, _ ...grpc.CallOption) (*service.ListWorkflowExecutionsResponse, error) {
	return p.list(ctx, r)
}
func (p providerStub) GetWorkflowExecutionHistory(ctx context.Context, r *service.GetWorkflowExecutionHistoryRequest, _ ...grpc.CallOption) (*service.GetWorkflowExecutionHistoryResponse, error) {
	return p.get(ctx, r)
}
func (p providerStub) DescribeWorkflowExecution(ctx context.Context, request *service.DescribeWorkflowExecutionRequest, _ ...grpc.CallOption) (*service.DescribeWorkflowExecutionResponse, error) {
	if p.describe != nil {
		return p.describe(ctx, request)
	}
	return &service.DescribeWorkflowExecutionResponse{}, nil
}

func TestSnapshotUsesProviderExecutionIdentity(t *testing.T) {
	provider := providerStub{describe: func(_ context.Context, request *service.DescribeWorkflowExecutionRequest) (*service.DescribeWorkflowExecutionResponse, error) {
		require.Equal(t, "app-run", request.Execution.WorkflowId)
		require.Equal(t, "provider-execution", request.Execution.RunId)
		return &service.DescribeWorkflowExecutionResponse{}, nil
	}}
	collector, err := NewCollector(provider, &collectionMemory{}, nil, "ns")
	require.NoError(t, err)
	require.NoError(t, collector.snapshot(context.Background(), &events.CollectionCheckpoint{Namespace: "ns", ExecutionID: "app-run", TemporalRunID: "provider-execution"}))
}

type collectionMemory struct {
	mu          sync.Mutex
	tracked     []events.TemporalExecution
	checkpoints []events.CollectionCheckpoint
	records     []events.Record
	lastID      int64
}

func (m *collectionMemory) CaptureStart(context.Context) (time.Time, error) {
	return time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC), nil
}
func (m *collectionMemory) TrackExecution(_ context.Context, e events.TemporalExecution) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tracked = append(m.tracked, e)
	return nil
}
func (m *collectionMemory) Collections(context.Context, []string, int) ([]events.CollectionCheckpoint, error) {
	return nil, nil
}
func (m *collectionMemory) CommitCollection(_ context.Context, expected int64, c events.CollectionCheckpoint, records []events.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expected != m.lastID {
		return events.ErrConflict
	}
	m.lastID = c.LastEventID
	m.checkpoints = append(m.checkpoints, c)
	m.records = append(m.records, records...)
	return nil
}

func TestCollectorReportsExpiredHistoryAndRetainsValidPrefixBeforeGap(t *testing.T) {
	for _, expired := range []bool{true, false} {
		t.Run(map[bool]string{true: "expired", false: "gap"}[expired], func(t *testing.T) {
			repository := &collectionMemory{}
			provider := providerStub{get: func(context.Context, *service.GetWorkflowExecutionHistoryRequest) (*service.GetWorkflowExecutionHistoryResponse, error) {
				if expired {
					return nil, status.Error(codes.NotFound, "retention expired")
				}
				return &service.GetWorkflowExecutionHistoryResponse{History: &historypb.History{Events: []*historypb.HistoryEvent{{EventId: 1}, {EventId: 3}}}}, nil
			}}
			collector, err := NewCollector(provider, repository, nil, "ns")
			require.NoError(t, err)
			err = collector.collect(context.Background(), events.CollectionCheckpoint{TemporalExecutionID: events.TemporalExecutionID("ns", "job", "run"), ExecutionID: "job", Namespace: "ns", TemporalRunID: "run", Status: "collecting"})
			require.Error(t, err)
			require.Len(t, repository.checkpoints, 1)
			require.NotEmpty(t, repository.checkpoints[0].Diagnostic)
			if expired {
				require.Equal(t, "unavailable", repository.checkpoints[0].Status)
			} else {
				require.Equal(t, int64(1), repository.checkpoints[0].LastEventID)
				require.Len(t, repository.records, 1)
			}
		})
	}
}

func TestCollectorPaginatesVisibilityAndResumesDuplicateHistoryPages(t *testing.T) {
	repository := &collectionMemory{}
	calls := 0
	provider := providerStub{list: func(_ context.Context, r *service.ListWorkflowExecutionsRequest) (*service.ListWorkflowExecutionsResponse, error) {
		require.Contains(t, r.Query, "FactoryWorkflowV1")
		require.NotContains(t, r.Query, "CloseTime")
		require.Contains(t, r.Query, "2026-10-20")
		calls++
		response := &service.ListWorkflowExecutionsResponse{Executions: []*workflowpb.WorkflowExecutionInfo{{Execution: &commonpb.WorkflowExecution{WorkflowId: "job", RunId: "run"}}}}
		if calls == 1 {
			require.Empty(t, r.NextPageToken)
			response.NextPageToken = []byte("next")
		} else {
			require.Equal(t, []byte("next"), r.NextPageToken)
		}
		return response, nil
	}, get: func(_ context.Context, r *service.GetWorkflowExecutionHistoryRequest) (*service.GetWorkflowExecutionHistoryResponse, error) {
		require.True(t, r.WaitNewEvent)
		require.Equal(t, "run", r.Execution.RunId)
		return &service.GetWorkflowExecutionHistoryResponse{History: &historypb.History{Events: []*historypb.HistoryEvent{{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED}, {EventId: 2, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED}}}}, nil
	}}
	collector, err := NewCollector(provider, repository, nil, "ns")
	require.NoError(t, err)
	start, _ := repository.CaptureStart(context.Background())
	require.NoError(t, collector.discover(context.Background(), start))
	require.Equal(t, 2, calls)
	checkpoint := events.CollectionCheckpoint{TemporalExecutionID: events.TemporalExecutionID("ns", "job", "run"), ExecutionID: "job", Namespace: "ns", TemporalRunID: "run", Status: "collecting"}
	require.NoError(t, collector.collect(context.Background(), checkpoint))
	require.Len(t, repository.records, 2)
	checkpoint = repository.checkpoints[len(repository.checkpoints)-1]
	require.Equal(t, int64(2), checkpoint.LastEventID)
	require.Equal(t, "complete", checkpoint.Status)
	checkpoint.Status = "collecting"
	require.NoError(t, collector.collect(context.Background(), checkpoint))
	require.Len(t, repository.records, 2)
}

func TestCollectorCancelsLongPollAndBoundsRequests(t *testing.T) {
	var mu sync.Mutex
	active, maximum := 0, 0
	entered := make(chan struct{}, 32)
	provider := providerStub{get: func(ctx context.Context, _ *service.GetWorkflowExecutionHistoryRequest) (*service.GetWorkflowExecutionHistoryResponse, error) {
		mu.Lock()
		active++
		maximum = max(maximum, active)
		mu.Unlock()
		entered <- struct{}{}
		<-ctx.Done()
		mu.Lock()
		active--
		mu.Unlock()
		return nil, ctx.Err()
	}}
	collector, err := NewCollector(provider, &collectionMemory{}, nil, "ns")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var group sync.WaitGroup
	for range 32 {
		group.Add(1)
		go func() {
			defer group.Done()
			_ = collector.collect(ctx, events.CollectionCheckpoint{TemporalExecutionID: "execution", ExecutionID: "job", Namespace: "ns", TemporalRunID: "run", Status: "collecting"})
		}()
	}
	for range 16 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("history requests did not start")
		}
	}
	select {
	case <-entered:
		t.Fatal("more than sixteen simultaneous provider requests")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	done := make(chan struct{})
	go func() { group.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("collector did not cancel")
	}
	mu.Lock()
	require.LessOrEqual(t, maximum, 16)
	mu.Unlock()
}
