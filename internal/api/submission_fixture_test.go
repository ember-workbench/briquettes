package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

type submissionMemory struct {
	mu        sync.Mutex
	items     map[string]executionmodel.SavedExecution
	saveError error
}

func (m *submissionMemory) Submission(_ context.Context, id string) (executionmodel.SavedExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.items[id]
	if !ok {
		return v, events.ErrNotFound
	}
	return v, nil
}
func (m *submissionMemory) SavePlanAndExecution(_ context.Context, p plans.Plan, e executionmodel.Snapshot, timeout time.Duration) (executionmodel.SavedExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveError != nil {
		return executionmodel.SavedExecution{}, m.saveError
	}
	if m.items == nil {
		m.items = map[string]executionmodel.SavedExecution{}
	}
	if v, ok := m.items[e.ExecutionID]; ok {
		return v, nil
	}
	v := executionmodel.SavedExecution{Plan: p, Snapshot: e, Timeout: timeout}
	data, _ := json.Marshal(v)
	_ = json.Unmarshal(data, &v)
	m.items[e.ExecutionID] = v
	return v, nil
}
func (m *submissionMemory) ConfirmStart(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.items[id]
	v.Confirmed = true
	m.items[id] = v
	return nil
}
