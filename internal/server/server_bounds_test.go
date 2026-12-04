package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
)

func TestConversationMessageBodyAndTextBudgets(t *testing.T) {
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
	require.NoError(t, err)
	for _, test := range []struct {
		name, text string
		status     int
	}{
		{"ASCII at byte limit", strings.Repeat("a", 1048576), http.StatusAccepted},
		{"maximum JSON escaping", strings.Repeat("\x01", 1048576), http.StatusAccepted},
		{"multibyte at byte limit", strings.Repeat("é", 524288), http.StatusAccepted},
		{"multibyte above byte limit", strings.Repeat("é", 524289), http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"request_id": "request-1", "text": test.text})
			require.NoError(t, err)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/conversations/foreman-1/messages", bytes.NewReader(body)))
			require.Equal(t, test.status, w.Code, w.Body.String())
		})
	}
	// Whitespace and optional answers remain subject to the independent envelope
	// budget even when the decoded text is small.
	body := `{"request_id":"request-1","text":"hello"}` + strings.Repeat(" ", 6356992)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/conversations/foreman-1/messages", strings.NewReader(body)))
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestConversationNameUTF8ByteLimit(t *testing.T) {
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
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
