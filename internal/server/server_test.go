package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/tests/fixtures/briquetteshttp"
)

type fakeService struct {
	create   func(context.Context, workitems.CreateRequest) (workitems.Detail, error)
	items    []workitems.Detail
	recorded func(context.Context, string, delegations.ExpertResponseEvent) error
}

func (s *fakeService) HandleExpertResponseEvent(ctx context.Context, id workitems.ID, event delegations.ExpertResponseEvent) error {
	return s.recorded(ctx, string(id), event)
}

func (s *fakeService) FindWorkItems(context.Context) ([]workitems.Detail, error) {
	return s.items, nil
}

func (s *fakeService) GetWorkItem(_ context.Context, id workitems.ID) (workitems.Detail, error) {
	if !id.Valid() {
		return workitems.Detail{}, apperr.ErrInvalid
	}
	for _, item := range s.items {
		if item.ID == string(id) {
			return item, nil
		}
	}
	return workitems.Detail{}, apperr.ErrNotFound
}

func (s *fakeService) CreateWorkItem(ctx context.Context, r workitems.CreateRequest) (workitems.ID, error) {
	if s.create == nil {
		return "", apperr.ErrUnavailable
	}
	w, err := s.create(ctx, r)
	if err == nil {
		s.items = append(s.items, w)
	}
	return workitems.ID(w.ID), err
}

func (*fakeService) CompleteFromWorkspace(context.Context, workitems.ID, string) error {
	return apperr.ErrUnavailable
}
func (*fakeService) CancelWorkItem(context.Context, workitems.ID, string) error {
	return apperr.ErrUnavailable
}

func (s *fakeService) ListByWorkItem(_ context.Context, id workitems.ID) ([]workitems.ConversationBinding, error) {
	for _, item := range s.items {
		if item.ID != string(id) {
			continue
		}
		bindings := []workitems.ConversationBinding{{WorkItemID: id, Session: workitems.Session{ExpertID: item.Foreman.ExpertID, SessionID: item.Foreman.SessionID}, IsForeman: true}}
		for name, expert := range item.Experts {
			bindings = append(bindings, workitems.ConversationBinding{WorkItemID: id, Session: workitems.Session{ExpertID: name, SessionID: expert.SessionID}})
		}
		return bindings, nil
	}
	return nil, apperr.ErrNotFound
}
func (s *fakeService) FindByContext(ctx context.Context, session string) (workitems.ConversationBinding, error) {
	for _, item := range s.items {
		bs, err := s.ListByWorkItem(ctx, workitems.ID(item.ID))
		if err != nil {
			return workitems.ConversationBinding{}, err
		}
		for _, b := range bs {
			if b.SessionID == session {
				return b, nil
			}
		}
	}
	return workitems.ConversationBinding{}, apperr.ErrNotFound
}

func newFixture(service interface {
	Commands
	Queries
	Responses
}, mcp http.Handler, options ...Options) (http.Handler, error) {
	var opts Options
	if len(options) != 0 {
		opts = options[0]
	}
	opts.Commands, opts.Queries = service, service
	opts.Surface, opts.Browser = BrowserSurface, briquetteshttp.Browser{}
	browserHandler, err := New(nil, opts)
	if err != nil {
		return nil, err
	}
	machine, err := New(mcp, Options{Surface: MachineSurface, Responses: service, Callback: briquetteshttp.Callback{}})
	if err != nil {
		return nil, err
	}
	return briquetteshttp.Combine(browserHandler, machine), nil
}

func TestRemovedCallbackRoute(t *testing.T) {
	h, err := newFixture(&fakeService{}, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/intakes/request-1/callback", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusNotFound, w.Code)
}

type repositoryFixture struct {
	Catalog
	items []repositories.Repository
}

func (f repositoryFixture) List(context.Context) ([]repositories.Repository, error) {
	return f.items, nil
}

func TestListRepositoriesExposesAllRetainedRepositories(t *testing.T) {
	cfg := repositoryFixture{items: []repositories.Repository{
		{ID: "101", Name: "example/first", URL: "https://github.com/example/first.git", DefaultBranch: "main", Available: true, AssignmentVersion: 1},
		{ID: "102", Name: "example/second", URL: "https://github.com/example/second.git", DefaultBranch: "trunk", Archived: true, AssignmentVersion: 3},
	}}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Catalog: cfg})
	require.NoError(t, err)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/repositories", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"repositories":[
	{"id":"101","name":"example/first","url":"https://github.com/example/first.git","default_branch":"main","archived":false,"available":true,"assignment_version":1},
	{"id":"102","name":"example/second","url":"https://github.com/example/second.git","default_branch":"trunk","archived":true,"available":false,"assignment_version":3}
	]}`, response.Body.String())
}

func TestTaskViewBodyAndTextBudgets(t *testing.T) {
	items := &fakeService{}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Agent: a2asrv.NewJSONRPCHandler(agentStub{}), Conversations: conversations.NewService(conversationClient{}, items)})
	require.NoError(t, err)
	for _, test := range []struct {
		name, text string
		status     int
	}{
		{"ASCII at byte limit", strings.Repeat("a", 1048576), http.StatusOK},
		{"maximum JSON escaping", strings.Repeat("\x01", 1048576), http.StatusOK},
		{"multibyte at byte limit", strings.Repeat("é", 524288), http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "send-1", "method": "SendMessage", "params": map[string]any{"message": map[string]any{"messageId": "message-1", "role": "ROLE_USER", "parts": []any{map[string]any{"text": test.text}}}}})
			require.NoError(t, err)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/a2a", bytes.NewReader(body)))
			require.Equal(t, test.status, w.Code, w.Body.String())
		})
	}
	// Whitespace and optional answers remain subject to the independent envelope
	// budget even when the decoded text is small.
	body := `{"jsonrpc":"2.0","id":"send-1","method":"SendMessage"}` + strings.Repeat(" ", 6356992)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/a2a", strings.NewReader(body)))
	require.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
}
