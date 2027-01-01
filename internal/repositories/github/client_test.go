package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInstallationCatalogueReadsAllPagesWithCurrentToken(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(token, []byte("initial"), 0600))
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		if page == "2" {
			require.Equal(t, "Bearer refreshed", r.Header.Get("Authorization"))
			_, _ = fmt.Fprint(w, `{"repositories":[{"id":42,"full_name":"example/second","clone_url":"https://github.com/example/second.git","default_branch":"trunk","archived":true}]}`)
			return
		}
		require.Equal(t, "Bearer initial", r.Header.Get("Authorization"))
		require.NoError(t, os.WriteFile(token, []byte("refreshed"), 0600))
		w.Header().Set("Link", "<"+server.URL+"/installation/repositories?page=2>; rel=\"next\"")
		_, _ = fmt.Fprint(w, `{"repositories":[{"id":41,"full_name":"example/first","clone_url":"https://github.com/example/first.git","default_branch":"main"}]}`)
	}))
	defer server.Close()
	client := New(token)
	client.baseURL = server.URL
	items, err := client.List(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "41", items[0].ID)
	require.Equal(t, "example/second", items[1].Name)
	require.True(t, items[1].Archived)
}

func TestResolveRepositoryUsesStableIdentity(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(token, []byte("installation"), 0600))
	for _, tc := range []struct {
		name, body string
		status     int
		wantError  bool
	}{
		{"renamed", `{"id":41,"full_name":"example/renamed","clone_url":"https://github.com/example/renamed.git","default_branch":"trunk"}`, 200, false},
		{"inaccessible", `{}`, 404, true},
		{"replacement", `{"id":42,"full_name":"example/old","clone_url":"https://github.com/example/old.git","default_branch":"main"}`, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/repositories/41", r.URL.Path)
				require.Equal(t, "Bearer installation", r.Header.Get("Authorization"))
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := New(token)
			client.baseURL = server.URL
			repo, err := client.Resolve(t.Context(), "41")
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "https://github.com/example/renamed.git", repo.URL)
		})
	}
}
