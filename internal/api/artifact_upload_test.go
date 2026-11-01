package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

func TestUploadArtifactContract(t *testing.T) {
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	server := httptest.NewServer(NewHandler(&restExecutions{}, Config{Artifacts: store, Token: "secret"}))
	defer server.Close()
	client, err := factoryclient.New(server.URL, "secret")
	require.NoError(t, err)
	original := bytes.Repeat([]byte("content"), 300000)
	first, err := client.Put(context.Background(), "job", "application/x-ndjson", bytes.NewReader(original))
	require.NoError(t, err)
	repeated, err := client.Put(context.Background(), "job", "application/x-ndjson", bytes.NewReader(original))
	require.NoError(t, err)
	require.Equal(t, first, repeated)
	reader, err := store.Open(context.Background(), "job", first)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(reader.Close) // Best-effort cleanup.
	downloaded, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, original, downloaded)
	for _, tc := range []struct {
		token, job, media string
		status            int
	}{
		{"wrong", "job", "application/json", 401}, {"", "job", "application/json", 401}, {"secret", "invalid!", "application/json", 400}, {"secret", "job", "image/png", 415},
	} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/executions/"+tc.job+"/artifacts", bytes.NewReader(original))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Content-Type", tc.media)
		response, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		if err := response.Body.Close(); err != nil {
			t.Fatal(err)
		}
		require.Equal(t, tc.status, response.StatusCode)
	}
}
