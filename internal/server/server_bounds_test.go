package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
)

func TestTaskViewBodyAndTextBudgets(t *testing.T) {
	items := &fakeService{}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Agent: a2asrv.NewJSONRPCHandler(agentStub{}), Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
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

func TestConversationNameUTF8ByteLimit(t *testing.T) {
	items := &fakeService{}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Agent: a2asrv.NewJSONRPCHandler(agentStub{}), Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
	require.NoError(t, err)
	for _, test := range []struct {
		characters, status int
	}{{8192, http.StatusCreated}, {8193, http.StatusBadRequest}} {
		body, err := json.Marshal(map[string]string{"request_id": "request-1", "name": strings.Repeat("é", test.characters)})
		require.NoError(t, err)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/conversations", bytes.NewReader(body)))
		require.Equal(t, test.status, w.Code, w.Body.String())
	}
}
