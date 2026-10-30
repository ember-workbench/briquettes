package repositories

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestVisitAssociationsUseTheStoredCanonicalID(t *testing.T) {
	ctx, pool, repository := visitRepository(t)
	// An arbitrary stored key proves readers do not reconstruct the derived key.
	insertVisit(t, ctx, pool, "durable-application-visit")
	record := visitRecord("first")
	persistAttempt(t, ctx, repository, record, 1)

	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Visits, 1)
	require.Len(t, detail.Attempts, 1)
	require.Len(t, detail.Sessions, 1)
	require.Equal(t, "durable-application-visit", detail.Visits[0].ID)
	require.Equal(t, "durable-application-visit", detail.Attempts[0].VisitID)
	require.Equal(t, "durable-application-visit", detail.Sessions[0].VisitID)

	output, err := repository.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, output.Items, 1)
	require.Equal(t, "durable-application-visit", output.Items[0].VisitID)

	original, err := repository.Record(ctx, "job", record.ID)
	require.NoError(t, err)
	require.Equal(t, "durable-application-visit", original.VisitID)
}

func TestActivityRetrySharesTheOriginalVisit(t *testing.T) {
	ctx, pool, repository := visitRepository(t)
	insertVisit(t, ctx, pool, "durable-application-visit")
	persistAttempt(t, ctx, repository, visitRecord("first"), 1)
	persistAttempt(t, ctx, repository, visitRecord("retry"), 2)

	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Visits, 1)
	require.Len(t, detail.Attempts, 2)
	require.Len(t, detail.Sessions, 2)
	for _, attempt := range detail.Attempts {
		require.Equal(t, detail.Visits[0].ID, attempt.VisitID)
	}
	for _, session := range detail.Sessions {
		require.Equal(t, detail.Visits[0].ID, session.VisitID)
	}
}

func TestReprocessingPreservesVisitIdentity(t *testing.T) {
	ctx, pool, repository := visitRepository(t)
	insertVisit(t, ctx, pool, "durable-application-visit")
	record := visitRecord("original")
	result := persistAttempt(t, ctx, repository, record, 1)
	before, err := repository.Record(ctx, "job", record.ID)
	require.NoError(t, err)
	require.Equal(t, "durable-application-visit", before.VisitID)

	require.NoError(t, repository.Reprocess(ctx, record.ID))
	require.NoError(t, repository.Publish(ctx, record.ID, 1, 2, "processed", "", result))

	after, err := repository.Record(ctx, "job", record.ID)
	require.NoError(t, err)
	require.Equal(t, before.VisitID, after.VisitID)
	output, err := repository.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, output.Items, 1, "only the selected generation should be returned")
	require.Equal(t, before.VisitID, output.Items[0].VisitID)
	require.Equal(t, 2, output.Items[0].Generation)
}

func TestVisitRemainsReadableWithoutTemporalMetadata(t *testing.T) {
	ctx, pool, repository := visitRepository(t)
	insertVisit(t, ctx, pool, "durable-application-visit")
	record := visitRecord("original")
	persistAttempt(t, ctx, repository, record, 1)

	_, err := pool.Exec(ctx, `DELETE FROM temporal_collections WHERE execution_id=@execution_id`, pgx.StrictNamedArgs{"execution_id": "job"})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM temporal_executions WHERE execution_id=@execution_id`, pgx.StrictNamedArgs{"execution_id": "job"})
	require.NoError(t, err)

	// New repository instances have neither process-local state nor a Temporal client.
	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Empty(t, detail.TemporalExecutions)
	require.Len(t, detail.Visits, 1)
	require.Equal(t, "durable-application-visit", detail.Visits[0].ID)
	require.Equal(t, "durable-application-visit", detail.Attempts[0].VisitID)
	require.Equal(t, "durable-application-visit", detail.Sessions[0].VisitID)

	retained, err := eventrepo.New(pool).Record(ctx, "job", record.ID)
	require.NoError(t, err)
	require.Equal(t, "durable-application-visit", retained.VisitID)
	output, err := eventrepo.New(pool).Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, output.Items, 1)
	require.Equal(t, "durable-application-visit", output.Items[0].VisitID)
}

func TestLaterCaptureFillsMissingVisitMetadata(t *testing.T) {
	ctx, pool, repository := visitRepository(t)
	sparse := visitRecord("sparse")
	sparse.WorkerID = ""
	require.NoError(t, repository.Ingest(ctx, []events.Record{sparse}))

	richer := sparse
	richer.ID = "richer"
	richer.WorkerID = "coder"
	richer.WorkerRevision = "revision-one"
	require.NoError(t, repository.Ingest(ctx, []events.Record{richer}))

	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Visits, 1)
	require.Equal(t, "coder", detail.Visits[0].WorkerID)
	require.Equal(t, "revision-one", detail.Visits[0].WorkerRevision)
	first, err := repository.Record(ctx, "job", sparse.ID)
	require.NoError(t, err)
	second, err := repository.Record(ctx, "job", richer.ID)
	require.NoError(t, err)
	require.Equal(t, first.VisitID, second.VisitID)
}

func TestConflictingVisitAssociationRollsBackPublication(t *testing.T) {
	for _, entity := range visitAssociationCases() {
		t.Run(entity.name, func(t *testing.T) {
			ctx, _, repository := visitRepository(t)
			first := visitRecord("first")
			first.AttemptID = "entity"
			first.SessionID = "entity"
			conflicting := first
			conflicting.ID = "conflicting"
			conflicting.StepID = "review"
			conflicting.Sequence = 2
			require.NoError(t, repository.Ingest(ctx, []events.Record{first, conflicting}))

			original := events.TransformResult{
				Events:     []events.Event{{Type: "message.completed", Payload: json.RawMessage(`{"text":"hello"}`)}},
				Projection: entity.projection("implement", 1),
			}
			require.NoError(t, repository.Publish(ctx, first.ID, 0, 1, "processed", "", original))
			replacement := original
			replacement.Projection = entity.projection("review", 1)

			err := repository.Publish(ctx, conflicting.ID, 0, 1, "processed", "", replacement)

			require.ErrorIs(t, err, events.ErrConflict)
			output, err := repository.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
			require.NoError(t, err)
			require.Len(t, output.Items, 1, "the conflicting event must not commit")
			retained, err := repository.Record(ctx, "job", conflicting.ID)
			require.NoError(t, err)
			require.Zero(t, retained.Processing.Generation)
		})
	}
}

func TestPartialCorrelationPreservesOrRejectsTheStoredAssociation(t *testing.T) {
	cases := []struct {
		name         string
		step         string
		number       int
		wantConflict bool
	}{
		{name: "omitted correlation", wantConflict: false},
		{name: "conflicting step", step: "review", wantConflict: true},
		{name: "conflicting visit number", number: 2, wantConflict: true},
	}
	for _, entity := range visitAssociationCases() {
		t.Run(entity.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					ctx, pool, repository := visitRepository(t)
					first := visitRecord("first")
					first.AttemptID = "entity"
					first.SessionID = "entity"
					next := source("next")
					next.AttemptID = "entity"
					next.SessionID = "entity"
					next.Sequence = 2
					require.NoError(t, repository.Ingest(ctx, []events.Record{first, next}))
					original := events.TransformResult{Projection: entity.projection("implement", 1)}
					require.NoError(t, repository.Publish(ctx, first.ID, 0, 1, "processed", "", original))
					replacement := events.TransformResult{Projection: entity.projection(tc.step, tc.number)}

					err := repository.Publish(ctx, next.ID, 0, 1, "processed", "", replacement)

					if tc.wantConflict {
						require.ErrorIs(t, err, events.ErrConflict)
					} else {
						require.NoError(t, err)
					}
					// Verify both the FK and JSON projection, independently of read-model joins.
					query := `SELECT visit_id,body->>'visit_id',body->>'step_id',(body->>'visit')::integer FROM ` + pgx.Identifier{entity.table}.Sanitize() + ` WHERE id=@id`
					var storedID, bodyID, step string
					var number int
					err = pool.QueryRow(ctx, query, pgx.StrictNamedArgs{"id": "entity"}).Scan(&storedID, &bodyID, &step, &number)
					require.NoError(t, err)
					require.NotEmpty(t, storedID)
					require.Equal(t, storedID, bodyID)
					require.Equal(t, "implement", step)
					require.Equal(t, 1, number)
				})
			}
		})
	}
}

func visitRepository(t *testing.T) (context.Context, *pgxpool.Pool, *eventrepo.Repository) {
	t.Helper()
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	return ctx, pool, testRepository(t, pool)
}

func visitRecord(id string) events.Record {
	record := source(id)
	record.Source = events.SourceCodex
	record.StepID = "implement"
	record.Visit = 1
	record.WorkerID = "coder"
	record.TemporalExecutionID = "engine"
	record.SessionID = id
	record.AttemptID = id + "-attempt"
	return record
}

func persistAttempt(t *testing.T, ctx context.Context, repository *eventrepo.Repository, record events.Record, number int) events.TransformResult {
	t.Helper()
	result := events.TransformResult{
		Events: []events.Event{{
			Type:    "message.completed",
			Payload: json.RawMessage(`{"item":{"id":"message","text":"hello"}}`),
		}},
		Projection: events.Projection{
			Attempt: &executionmodel.Attempt{
				ID:                  record.AttemptID,
				TemporalExecutionID: record.TemporalExecutionID,
				StepID:              record.StepID,
				Visit:               record.Visit,
				WorkerID:            record.WorkerID,
				ActivityID:          "implement/1/agent",
				Attempt:             number,
				State:               "running",
			},
			Session: &events.Session{
				ID:          record.SessionID,
				Correlation: record.Correlation,
				State:       "running",
			},
		},
	}
	require.NoError(t, repository.Ingest(ctx, []events.Record{record}))
	require.NoError(t, repository.Publish(ctx, record.ID, 0, 1, "processed", "", result))
	return result
}

func insertVisit(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string) {
	t.Helper()
	visit := executionmodel.Visit{
		ID:                  id,
		TemporalExecutionID: "engine",
		StepID:              "implement",
		Visit:               1,
		WorkerID:            "coder",
		State:               "running",
	}
	body, err := json.Marshal(visit)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO step_visits(id,execution_id,temporal_execution_id,step_id,visit_number,body)
 VALUES(@id,@execution_id,@scope,@step,@number,@body)`, pgx.StrictNamedArgs{
		"id":           id,
		"execution_id": "job",
		"scope":        visit.TemporalExecutionID,
		"step":         visit.StepID,
		"number":       visit.Visit,
		"body":         body,
	})
	require.NoError(t, err)
}

type visitAssociationCase struct {
	name       string
	table      string
	projection func(step string, number int) events.Projection
}

func visitAssociationCases() []visitAssociationCase {
	return []visitAssociationCase{
		{
			name:  "attempt",
			table: "activity_attempts",
			projection: func(step string, number int) events.Projection {
				return events.Projection{Attempt: &executionmodel.Attempt{
					ID:      "entity",
					StepID:  step,
					Visit:   number,
					Attempt: 1,
				}}
			},
		},
		{
			name:  "session",
			table: "agent_sessions",
			projection: func(step string, number int) events.Projection {
				return events.Projection{Session: &events.Session{
					ID:          "entity",
					Correlation: events.Correlation{StepID: step, Visit: number},
				}}
			},
		},
	}
}
