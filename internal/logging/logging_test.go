package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEnrichmentPreservesCancellationAndDeadline(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	parent, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	ctx := Enrich(parent, slog.String(JobID, "job"))
	child := NewContext(ctx, slog.String(StepID, "implement"))
	actual, ok := child.Deadline()
	require.True(t, ok)
	require.Equal(t, deadline, actual)
	cancel()
	select {
	case <-child.Done():
	default:
		t.Fatal("logging context detached parent cancellation")
	}
	require.ErrorIs(t, child.Err(), context.Canceled)
}

func TestScopeEnrichmentReachesParentAndChildLogs(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil))).With("service", "api")
	ctx := NewContext(context.Background(), slog.String(RequestID, "request-1"))
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	Enrich(child, slog.String(JobID, "job-1"))
	logger.InfoContext(ctx, "request completed")
	logger.InfoContext(child, "job submitted")
	decoder := json.NewDecoder(&output)
	for range 2 {
		var record map[string]any
		require.NoError(t, decoder.Decode(&record))
		require.Equal(t, "request-1", record["request_id"])
		require.Equal(t, "job-1", record["job_id"])
		require.Equal(t, "api", record["service"])
	}
}

func TestNewScopeDoesNotLeakIntoAnotherLifecycle(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil)))
	parent := NewContext(context.Background(), slog.String(JobID, "parent"))
	child := NewContext(parent, slog.String(JobID, "child"))
	Enrich(child, slog.String(StepID, "implement"))
	logger.InfoContext(parent, "parent")
	logger.InfoContext(child, "child")
	logger.InfoContext(context.Background(), "unscoped")
	decoder := json.NewDecoder(&output)
	var record map[string]any
	require.NoError(t, decoder.Decode(&record))
	require.Equal(t, "parent", record["job_id"])
	require.NotContains(t, record, "step_id")
	record = nil
	require.NoError(t, decoder.Decode(&record))
	require.Equal(t, "child", record["job_id"])
	require.Equal(t, "implement", record["step_id"])
	record = nil
	require.NoError(t, decoder.Decode(&record))
	require.NotContains(t, record, "job_id")
}

func TestScopeSupportsConcurrentEnrichmentAndLogging(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil)))
	ctx := NewContext(context.Background(), slog.String(JobID, "job"))
	var workers sync.WaitGroup
	for range 10 {
		workers.Go(func() {
			Enrich(ctx, slog.Int(Attempt, 2))
			logger.InfoContext(ctx, "activity")
		})
	}
	workers.Wait()
	decoder := json.NewDecoder(&output)
	for range 10 {
		var record map[string]any
		require.NoError(t, decoder.Decode(&record))
		require.Equal(t, "job", record["job_id"])
		require.Equal(t, float64(2), record["attempt"])
	}
}
