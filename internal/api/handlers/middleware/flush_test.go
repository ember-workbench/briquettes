package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoggingWrapperPreservesFlusherForStreamingConsumers(t *testing.T) {
	recorder := httptest.NewRecorder()
	LogRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		flusher.Flush()
	})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	require.True(t, recorder.Flushed)
	require.Equal(t, 200, recorder.Code)
}
