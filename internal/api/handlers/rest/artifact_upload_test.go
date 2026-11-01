package rest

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

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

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
	handler := NewHandler(&restExecutions{}, Config{Artifacts: store})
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
			req := httptest.NewRequest(http.MethodPost, "/api/executions/job/artifacts", tc.reader)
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
	request := httptest.NewRequest(http.MethodPost, "/api/executions/job/artifacts", reader)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	NewHandler(&restExecutions{}, Config{Artifacts: store}).ServeHTTP(w, request)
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
	handler := NewHandler(&restExecutions{}, Config{Artifacts: store})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(&shortUploadDeadline{ResponseWriter: w}, r)
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(conn.Close) // Best-effort cleanup.
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = io.WriteString(conn, "POST /api/executions/job/artifacts HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer secret\r\nContent-Type: application/octet-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
	require.NoError(t, err)
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	require.Equal(t, 500, response.StatusCode)
	manifests, err := filepath.Glob(filepath.Join(root, "job", "objects", "*.json"))
	require.NoError(t, err)
	require.Empty(t, manifests)
}
