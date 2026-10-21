package api

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	"github.com/stretchr/testify/require"
)

func TestUploadArtifactContract(t *testing.T) {
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	server := httptest.NewServer(NewHandler(&restJobs{}, Config{Artifacts: store, History: &HistoryConfig{IngestToken: "secret"}}))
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
	defer reader.Close()
	downloaded, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, original, downloaded)
	for _, tc := range []struct {
		token, job, media string
		status            int
	}{
		{"wrong", "job", "application/json", 401}, {"", "job", "application/json", 401}, {"secret", "invalid!", "application/json", 400}, {"secret", "job", "image/png", 415},
	} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/internal/jobs/"+tc.job+"/artifacts", bytes.NewReader(original))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Content-Type", tc.media)
		response, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		response.Body.Close()
		require.Equal(t, tc.status, response.StatusCode)
	}
}

type interruptedUpload struct{ sent bool }

func (r *interruptedUpload) Read(p []byte) (int, error) {
	if r.sent {
		return 0, io.ErrUnexpectedEOF
	}
	r.sent = true
	return copy(p, "partial"), nil
}
func TestUploadArtifactRejectsPartial(t *testing.T) {
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	handler := NewHandler(&restJobs{}, Config{Artifacts: store, History: &HistoryConfig{IngestToken: "secret"}})
	for _, tc := range []struct {
		name   string
		reader io.Reader
		length int64
		status int
	}{
		{"broken", &interruptedUpload{}, -1, 500},
		{"declared", bytes.NewReader(nil), 64<<20 + 1, 413},
		{"chunked", io.LimitReader(zeroReader{}, 64<<20+1), -1, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/internal/jobs/job/artifacts", tc.reader)
			req.ContentLength = tc.length
			req.Header.Set("Authorization", "Bearer secret")
			req.Header.Set("Content-Type", "application/octet-stream")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}
	ref, err := artifact.NewReference("application/octet-stream", "9834a14ab9bcaa0f6a8da71073617eac8f004e596a3fa11d807b84631b825d9d")
	require.NoError(t, err)
	_, err = store.Open(context.Background(), "job", ref)
	require.Error(t, err)
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Reading the first byte requires the store to have opened its temporary file.
// This catches validators buffering the binary request before storage starts.
func TestUploadValidationStreams(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.New(root)
	require.NoError(t, err)
	reader := &storageProbe{root: root}
	request := httptest.NewRequest(http.MethodPost, "/internal/jobs/job/artifacts", reader)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	NewHandler(&restJobs{}, Config{Artifacts: store, History: &HistoryConfig{IngestToken: "secret"}}).ServeHTTP(w, request)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.True(t, reader.started)
}

type storageProbe struct {
	root          string
	started, done bool
}

func (r *storageProbe) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	files, _ := filepath.Glob(filepath.Join(r.root, "job", "objects", ".object-*"))
	r.started = len(files) > 0
	return copy(p, "streamed"), nil
}

// Use a real server so the response-controller read deadline must interrupt a
// blocked chunked request read. The wrapper shortens only the test's deadline.
type shortUploadDeadline struct {
	http.ResponseWriter
	deadline time.Time
}

func (w *shortUploadDeadline) SetReadDeadline(deadline time.Time) error {
	w.deadline = deadline
	if !deadline.IsZero() {
		deadline = time.Now().Add(25 * time.Millisecond)
	}
	return http.NewResponseController(w.ResponseWriter).SetReadDeadline(deadline)
}
func (w *shortUploadDeadline) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func TestUploadReadDeadlineInterruptsStalledBody(t *testing.T) {
	root := t.TempDir()
	store, err := artifact.New(root)
	require.NoError(t, err)
	handler := NewHandler(&restJobs{}, Config{Artifacts: store, History: &HistoryConfig{IngestToken: "secret"}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(&shortUploadDeadline{ResponseWriter: w}, r)
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = io.WriteString(conn, "POST /internal/jobs/job/artifacts HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer secret\r\nContent-Type: application/octet-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
	require.NoError(t, err)
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 500, response.StatusCode)
	manifests, err := filepath.Glob(filepath.Join(root, "job", "objects", "*.json"))
	require.NoError(t, err)
	require.Empty(t, manifests)
}
