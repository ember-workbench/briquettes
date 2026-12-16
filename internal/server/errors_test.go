package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type unavailableService struct{ fakeService }

func (unavailableService) FindWorkItems(context.Context) ([]workitems.WorkItem, error) {
	return nil, unavailableCause()
}

func (unavailableService) GetWorkItem(context.Context, string) (workitems.WorkItem, error) {
	return workitems.WorkItem{}, unavailableCause()
}

func (unavailableService) CancelWorkItem(context.Context, string) error {
	return unavailableCause()
}

func unavailableCause() error {
	return fmt.Errorf("coordination request failed: %w", errors.Join(workitems.ErrUnavailable, errors.New("private provider diagnostic")))
}

func TestHTTPApplicationFailuresLogCauseOnceWithoutExposingIt(t *testing.T) {
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/work-items"},
		{http.MethodGet, "/api/work-items/item-1"},
		{http.MethodPost, "/api/work-items/item-1/cancel"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			service := &unavailableService{}
			h, err := newFixture(service, http.NotFoundHandler(), Options{Canceler: service})
			require.NoError(t, err)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			require.Equal(t, http.StatusServiceUnavailable, w.Code)
			require.NotContains(t, w.Body.String(), "private provider diagnostic")
			require.Equal(t, 1, strings.Count(logs.String(), `"level":"ERROR"`))
			require.Contains(t, logs.String(), "private provider diagnostic")
		})
	}
}
