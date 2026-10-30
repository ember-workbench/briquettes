package api

import (
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAPIDownload(t *testing.T) {
	want, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	for _, token := range []string{"", "configured-token"} {
		for _, method := range []string{"GET", "HEAD"} {
			t.Run(method+"/"+token, func(t *testing.T) {
				handler := NewHandler(&restExecutions{}, Config{Token: token})
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(method, "/openapi.yaml", nil))
				require.Equal(t, 200, response.Code)
				require.Equal(t, "application/yaml", response.Header().Get("Content-Type"))
				require.Equal(t, `attachment; filename="openapi.yaml"`, response.Header().Get("Content-Disposition"))
				require.Equal(t, strconv.Itoa(len(want)), response.Header().Get("Content-Length"))
				if method == "GET" {
					require.Equal(t, want, response.Body.Bytes())
				} else {
					require.Empty(t, response.Body.Bytes())
				}
			})
		}
	}
}
