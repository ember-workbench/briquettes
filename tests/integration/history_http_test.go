package integration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func TestGeneratedIngestionCommitsOriginalsBeforeAcknowledging(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repository := seededEventRepository(t, pool)
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler(nil, api.Config{
		Executions: executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil),
		Token:      "synthetic-ingestion",
		Artifacts:  store,
		Events:     &rest.EventsConfig{Ingestor: events.NewIngestor(repository, store), Queries: events.NewQueries(repository)},
	}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL, wire.WithRequestEditorFn(func(ctx context.Context, r *http.Request) error {
		r.Header.Set("Authorization", "Bearer synthetic-ingestion")
		return nil
	}))
	require.NoError(t, err)
	original := []byte{0xff, 0, 0x80, 10}
	record := wire.SourceRecord{
		EnvelopeVersion: 2,
		Id:              "record",
		ExecutionId:     "job",
		Source:          wire.SourceRecordSource("worker"),
		Format:          "output.chunk",
		FormatVersion:   "1",
		CapturedAt:      time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC),
		Sequence:        1,
		Body:            wire.SourceBody{Inline: &original, Size: 4},
	}
	ack, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{record}})
	require.NoError(t, err)
	require.Equal(t, 200, ack.StatusCode())
	require.Equal(t, []string{"record"}, ack.JSON200.EventIds)
	stored, err := repository.Record(ctx, "job", "record")
	require.NoError(t, err)
	require.Equal(t, original, *stored.Record.Body.Inline)
	raw, err := client.GetSourceRecordWithResponse(ctx, "job", "record")
	require.NoError(t, err)
	require.Equal(t, 200, raw.StatusCode())
	require.Equal(t, original, *raw.JSON200.Record.Body.Inline)
	require.Equal(t, "pending", string(raw.JSON200.Processing.Status))
	artifactData := strings.Repeat("x", 4194305)
	ref, err := store.Put(ctx, "job", "application/octet-stream", strings.NewReader(artifactData))
	require.NoError(t, err)
	largeRecord := record
	largeRecord.Id = "artifact"
	largeRecord.Sequence = 2
	largeRecord.Body = wire.SourceBody{
		Size:     4194305,
		Artifact: &wire.ArtifactReference{Id: ref.ID, Digest: ref.Digest, MediaType: ref.MediaType},
	}
	largeAck, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{largeRecord}})
	require.NoError(t, err)
	require.Equal(t, 200, largeAck.StatusCode())
	largeDetail, err := client.GetSourceRecordWithResponse(ctx, "job", "artifact")
	require.NoError(t, err)
	require.Equal(t, ref.ID, largeDetail.JSON200.Record.Body.Artifact.Id)
	largeRecord.Id = "wrong-size"
	largeRecord.Body.Size = 9
	wrongSize, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{largeRecord}})
	require.NoError(t, err)
	require.Equal(t, 400, wrongSize.StatusCode())
	duplicate, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{record}})
	require.NoError(t, err)
	require.Equal(t, 200, duplicate.StatusCode())
	changed := record
	altered := []byte("other")
	changed.Body = wire.SourceBody{Inline: &altered, Size: 5}
	conflict, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{changed}})
	require.NoError(t, err)
	require.Equal(t, 409, conflict.StatusCode())
	newRecord := record
	newRecord.Id = "rollback"
	batchConflict, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{newRecord, changed}})
	require.NoError(t, err)
	require.Equal(t, 409, batchConflict.StatusCode())
	_, err = repository.Record(ctx, "job", "rollback")
	require.ErrorIs(t, err, events.ErrNotFound)
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	pool.Close()
	failure, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{record}})
	require.NoError(t, err)
	require.Equal(t, 503, failure.StatusCode())
}

func TestHistoryIngestionAuthorizationAndLimits(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repository := eventrepo.New(pool)
	server := httptest.NewServer(api.NewHandler(nil, api.Config{
		Executions: executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil),
		Token:      "synthetic-ingestion",
		Events:     &rest.EventsConfig{Ingestor: events.NewIngestor(repository, nil), Queries: events.NewQueries(repository)},
	}))
	defer server.Close()
	for _, credential := range []string{"", "Bearer wrong"} {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/events", strings.NewReader("not json"))
		require.NoError(t, err)
		request.Header.Set("Authorization", credential)
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		require.Equal(t, 401, response.StatusCode)
		require.NoError(t, response.Body.Close())
	}
	client, err := wire.NewClientWithResponses(server.URL, wire.WithRequestEditorFn(func(ctx context.Context, r *http.Request) error {
		r.Header.Set("Authorization", "Bearer synthetic-ingestion")
		return nil
	}))
	require.NoError(t, err)
	inline := []byte("content")
	record := wire.SourceRecord{
		EnvelopeVersion: 2,
		Id:              "record",
		ExecutionId:     "job",
		Source:          wire.SourceRecordSource("worker"),
		Format:          "output.chunk",
		FormatVersion:   "1",
		CapturedAt:      time.Now().UTC(),
		Sequence:        1,
		Body:            wire.SourceBody{Inline: &inline, Size: 99},
	}
	invalid, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{record}})
	require.NoError(t, err)
	require.Equal(t, 400, invalid.StatusCode())
	record.Body.Size = int64(len(inline))
	batch := make([]wire.SourceRecord, 129)
	for i := range batch {
		batch[i] = record
		batch[i].Id = fmt.Sprintf("record-%d", i)
		batch[i].Sequence = int64(i + 1)
	}
	large, err := client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: batch})
	require.NoError(t, err)
	require.Equal(t, 413, large.StatusCode())
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/events", io.MultiReader(strings.NewReader(strings.Repeat(" ", 16777216)), strings.NewReader(`{"events":[]}`)))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer synthetic-ingestion")
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	require.Equal(t, 413, response.StatusCode)
	require.NoError(t, response.Body.Close())
	job, err := executionrepo.New(pool).Executions(ctx, executionmodel.Filter{Limit: 100})
	require.NoError(t, err)
	require.Empty(t, job.Items)
}
