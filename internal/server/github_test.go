package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/githubapp"
)

type fakeGitHub struct{ err error }

func (f fakeGitHub) GetInstallation(_ context.Context, id int64) (githubapp.Installation, error) {
	return githubapp.Installation{ID: id, Account: "ember-workbench", RepositorySelection: "selected"}, f.err
}

func TestGitHubInstallationEndpoint(t *testing.T) {
	for _, tt := range []struct {
		name   string
		reader GitHubReader
		path   string
		status int
	}{
		{"connected", fakeGitHub{}, "/api/github/installations/42", 200},
		{"disabled", nil, "/api/github/installations/42", 503},
		{"missing", fakeGitHub{githubapp.ErrNotFound}, "/api/github/installations/42", 404},
		{"failure", fakeGitHub{errors.New("private upstream detail")}, "/api/github/installations/42", 503},
		{"invalid", fakeGitHub{}, "/api/github/installations/0", 400},
		{"negative", fakeGitHub{}, "/api/github/installations/-1", 400},
		{"not numeric", fakeGitHub{}, "/api/github/installations/nope", 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h, err := New(&fakeService{}, http.NotFoundHandler(), Options{GitHub: tt.reader})
			require.NoError(t, err)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
			require.Equal(t, tt.status, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), "private upstream detail")
			if tt.status == 200 {
				require.JSONEq(t, `{"id":42,"account":"ember-workbench","repository_selection":"selected"}`, w.Body.String())
			}
		})
	}
}
