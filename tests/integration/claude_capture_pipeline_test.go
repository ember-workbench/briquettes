package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/events/transport"
	"github.com/ember-workbench/briquettes/internal/harness"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// This adapter uses the real generated HTTP client, exercising source-enum
// validation, original persistence and acknowledgement during CLI capture.
type httpCaptureAppender struct{ client *wire.ClientWithResponses }

func (a httpCaptureAppender) Append(ctx context.Context, r events.Record) error {
	response, err := a.client.IngestEventsWithResponse(ctx, wire.EventBatch{Events: []wire.SourceRecord{transport.ToRecord(r)}})
	if err != nil {
		return err
	}
	if response.StatusCode() != http.StatusOK {
		return fmt.Errorf("capture HTTP status %d: %s", response.StatusCode(), response.Body)
	}
	return nil
}
func (a httpCaptureAppender) AppendContent(ctx context.Context, r events.Record, _ string, body io.Reader, size int64) error {
	data, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return err
	}
	r.Body = events.InlineBody(data)
	return a.Append(ctx, r)
}

func TestClaudeCLIThroughGeneratedIngestionAndProcessor(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := seededEventRepository(t, pool)
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler(nil, api.Config{
		Executions: executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil),
		Token:      "synthetic",
		Artifacts:  store,
		Events:     &rest.EventsConfig{Ingestor: events.NewIngestor(repo, store), Queries: events.NewQueries(repo)},
	}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL, wire.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
		r.Header.Set("Authorization", "Bearer synthetic")
		return nil
	}))
	require.NoError(t, err)
	fixture, err := os.ReadFile("../../internal/events/testdata/claude-2.1.287.jsonl")
	require.NoError(t, err)
	binary := filepath.Join(t.TempDir(), "claude-fixture")
	require.NoError(t, os.WriteFile(binary, append([]byte("#!/bin/sh\ncat <<'FIXTURE'\n"), append(fixture, []byte("FIXTURE\n")...)...), 0700))
	session, err := capture.NewFactory(httpCaptureAppender{client}, events.Model{
		Backend:         "claude",
		CLIVersion:      "2.1.287",
		RequestedModel:  "glm-5.3",
		SelectionPolicy: "explicit",
	}, nil).Begin(ctx, capture.SessionInput{
		Correlation: events.Correlation{ExecutionID: "job"},
		Directory:   t.TempDir(),
		Prompt:      "read the file",
		Schema:      json.RawMessage(`{"type":"object"}`),
	})
	require.NoError(t, err)
	t.Setenv("CAPTURE_MODEL_KEY", "synthetic")
	briquettes, err := harness.New(harness.Config{Command: binary})
	require.NoError(t, err)
	answer, err := briquettes.Run(ctx, harness.Request{
		Runtime: &agentconfig.Runtime{
			Harness: "claude", Model: "glm-5.3",
			Provider: agentconfig.Provider{URL: "https://model.example/v1", APIKeyEnv: "CAPTURE_MODEL_KEY"},
		},
		Repo:         t.TempDir(),
		Prompt:       "read the file",
		Observer:     session,
		ResultSchema: []byte(`{"type":"object"}`),
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"Done"}`, answer)
	session.Response([]byte(answer))
	session.Accept(nil)
	session.Finish()
	processor := events.NewProcessor(repo, store, map[string]events.Transformer{"worker": events.WorkerTransformer{}, "claude": events.ClaudeTransformer{}})
	for {
		worked, err := processor.ProcessNext(ctx)
		require.NoError(t, err)
		if !worked {
			break
		}
	}
	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Sessions, 1)
	require.Equal(t, "accepted", detail.Sessions[0].State)
	require.True(t, detail.Sessions[0].CaptureComplete)
	require.Equal(t, int64(250), *detail.Sessions[0].Usage.InputTokens)
	events, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	var original []byte
	for _, event := range events.Items {
		if event.Source != "claude" {
			continue
		}
		record, err := repo.Record(ctx, "job", event.SourceRecordID)
		require.NoError(t, err)
		require.Equal(t, "claude.stream-json", record.Record.Format)
		require.Equal(t, "2.1.287", record.Record.FormatVersion)
		if event.Type == "message.completed" {
			require.NotContains(t, string(event.Payload), `"role"`)
		}
	}
	rows, err := pool.Query(ctx, `SELECT body FROM source_records WHERE source='claude' ORDER BY source_sequence`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var body []byte
		require.NoError(t, rows.Scan(&body))
		original = append(original, body...)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, fixture, original)
}
