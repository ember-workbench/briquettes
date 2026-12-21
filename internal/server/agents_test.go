package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

type profilesFixture struct{ t *testing.T }

func (f profilesFixture) ListAgents(_ context.Context, namespace string, archived bool) ([]agents.Summary, error) {
	require.Equal(f.t, "workspace", namespace)
	return []agents.Summary{{ID: agents.ID(uuid.MustParse("11111111-1111-4111-8111-111111111111")), Name: "same-name", Archived: archived, Readiness: agents.Unknown}}, nil
}
func (f profilesFixture) GetAgent(_ context.Context, namespace string, id agents.ID) (agents.Profile, error) {
	require.Equal(f.t, "workspace", namespace)
	if uuid.UUID(id).String() != "11111111-1111-4111-8111-111111111111" {
		return agents.Profile{}, apperr.ErrNotFound
	}
	return agents.Profile{Summary: agents.Summary{ID: id, Name: "same-name", Readiness: agents.Ready},
		Skills:                   []string{"engineering-quality"},
		ToolServers:              []agents.ToolServer{{Name: "tools", AllTools: true, RequireApproval: true, Tools: []agents.Tool{{Name: "selected-without-description"}}}},
		Subagents:                []agents.SubagentView{{Alias: "editor", Target: "missing", Mode: "AsTool"}},
		NetworkPolicies:          []agents.NetworkPolicy{{Name: "docs", Available: true, Destinations: []agents.Destination{{Origin: "https://docs.example.com", Headers: []string{"Authorization"}}}}, {Name: "unresolved"}},
		Instructions:             agents.Prompt{Body: "# Configured prompt", Available: true},
		PromptSources:            []agents.PromptDocument{{Name: "handbook", Alias: "guide", Available: true, Entries: []agents.PromptEntry{{Key: "guide", Body: "Supporting prompt"}}}},
		PreviousRevisionPrepared: true,
		Notices:                  []agents.Notice{agents.NetworkAccessUnconfirmed, agents.ConfigurationWarning}}, nil
}

func TestAgentCatalogueWireAndAuthorization(t *testing.T) {
	service := &fakeService{}
	h, err := New(nil, Options{Commands: service, Queries: service, Surface: BrowserSurface,
		Browser: browserFixture{expires: time.Now().Add(time.Hour)}, Namespace: "workspace", AgentProfiles: profilesFixture{t: t},
		UI: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })})
	require.NoError(t, err)
	for _, test := range []struct {
		path     string
		signedIn bool
		status   int
		contains string
	}{
		{path: "/api/agents", status: 401},
		{path: "/api/agents/11111111-1111-4111-8111-111111111111", status: 401},
		{path: "/agents", status: 303},
		{path: "/agents/11111111-1111-4111-8111-111111111111", status: 303},
		{path: "/api/agents", signedIn: true, status: 200, contains: `"archived":false`},
		{path: "/api/agents?archived=true", signedIn: true, status: 200, contains: `"archived":true`},
		{path: "/api/agents?archived=invalid", signedIn: true, status: 400},
		{path: "/api/agents/invalid", signedIn: true, status: 400},
		{path: "/api/agents/22222222-2222-4222-8222-222222222222", signedIn: true, status: 404},
		{path: "/api/agents/11111111-1111-4111-8111-111111111111", signedIn: true, status: 200, contains: `"previous_revision_prepared":true`},
		{path: "/agents/11111111-1111-4111-8111-111111111111", signedIn: true, status: 200},
	} {
		t.Run(test.path+test.contains, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, browserOrigin+test.path, nil)
			if test.signedIn {
				r.AddCookie(&http.Cookie{Name: github.SessionCookie, Value: "fixture"})
				r.Header.Set("X-Briquettes-User-ID", "42")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			require.Equal(t, test.status, w.Code, w.Body.String())
			if w.Code == http.StatusOK && len(test.path) > len("/api/agents/") && test.path[:len("/api/agents/")] == "/api/agents/" {
				var body any
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				spec, err := briquettesapi.GetSpec()
				require.NoError(t, err)
				require.NoError(t, spec.Components.Schemas["AgentProfile"].Value.VisitJSON(body))
				require.Contains(t, w.Body.String(), `"body":"# Configured prompt"`)
				require.Contains(t, w.Body.String(), `"require_approval":true`)
				require.Contains(t, w.Body.String(), `"all_tools":true`)
				require.Contains(t, w.Body.String(), `"headers":["Authorization"]`)
				require.Contains(t, w.Body.String(), `"notices":["network_access_unconfirmed","configuration_warning"]`)
				require.Contains(t, w.Body.String(), `"entries":[{"body":"Supporting prompt","key":"guide"}]`)
				for _, field := range []string{"namespace", "kind", "template_name", "runtime", "observed_generation", "conditions", "model_conditions", "warnings", "desired_revision", "latest_successful_revision"} {
					require.NotContains(t, w.Body.String(), `"`+field+`":`)
				}
			}
			if test.contains != "" {
				require.Contains(t, w.Body.String(), test.contains)
			}
			if test.path == "/api/agents" && test.signedIn {
				require.JSONEq(t, `{"agents":[{"id":"11111111-1111-4111-8111-111111111111","name":"same-name","description":"","archived":false,"readiness":"unknown","harness":"","provider":"","model":""}]}`, w.Body.String())
			}
		})
	}
}
