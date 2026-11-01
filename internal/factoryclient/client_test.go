package factoryclient

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFactoryClient(t *testing.T) {
	for _, body := range []string{`{}`, `{"id":"bad","digest":"bad","media_type":"application/json"}`, string(bytes.Repeat([]byte("a"), 65537))} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body)) // A disconnected test client cannot receive the response.
		}))
		client, err := New(server.URL, "secret")
		require.NoError(t, err)
		_, err = client.Put(context.Background(), "job", "application/json", bytes.NewBufferString("{}"))
		require.Error(t, err)
		server.Close()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	client, err := New(server.URL, "secret")
	require.NoError(t, err)
	_, err = client.Put(context.Background(), "job", "application/json", bytes.NewBufferString("{}"))
	var responseError *ResponseError
	require.True(t, errors.As(err, &responseError))
	require.Equal(t, 503, responseError.StatusCode)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.Put(ctx, "job", "application/json", bytes.NewBufferString("{}"))
	require.ErrorIs(t, err, context.Canceled)
}
