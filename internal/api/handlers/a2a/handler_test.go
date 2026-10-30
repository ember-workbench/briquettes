package a2a

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type fakeExecutions struct{}

func (*fakeExecutions) Submit(context.Context, executionapp.Request) (executionapp.Submission, error) {
	return executionapp.Submission{}, nil
}
func (*fakeExecutions) Status(context.Context, string) (executionmodel.Execution, error) {
	return executionmodel.Execution{ID: "example", State: "completed"}, nil
}
func (*fakeExecutions) Cancel(context.Context, string) error { return nil }
func TestDirectA2AHandler(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/a2a", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tasks/get","params":{"id":"example"}}`))
	r.Header.Set("Content-Type", "application/json")
	NewHandler(&fakeExecutions{}).ServeHTTP(w, r)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"state":"completed"`)
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		NewAgentCardHandler("https://factory.example").ServeHTTP(w, httptest.NewRequest(method, "/.well-known/agent-card.json", nil))
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Body.String(), "https://factory.example/api/a2a")
	}
}

func TestAgentCardSecurity(t *testing.T) {
	card := agentCard("http://api")
	require.Contains(t, card.SecuritySchemes, a2a.SecuritySchemeName("APIBearer"))
	require.NotEmpty(t, card.Security)
}
