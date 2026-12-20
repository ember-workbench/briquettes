package agents

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestInvalidChangesNeverOpenATransaction(t *testing.T) {
	s := NewService("team", nil, nil)
	require.Error(t, s.ApplyAgent(t.Context(), "review", &Agent{HarnessName: "runtime"}))
	require.Error(t, s.ApplyAgent(t.Context(), "review", &Agent{ID: ID(uuid.New())}))
	require.Error(t, s.ApplyHarness(t.Context(), "runtime", &Harness{ID: uuid.New()}))
	require.Error(t, s.ApplyHarness(t.Context(), "", nil))
	require.Error(t, s.ApplyTemplate(t.Context(), "review", &AgentTemplate{ID: uuid.New(), Model: &ModelReference{}}))
	require.Error(t, s.ApplyHarness(t.Context(), "runtime", &Harness{ID: uuid.New(), Runtime: "kagent", Models: map[ModelPurpose]ModelReference{"memory": {Name: "model"}}}))
	require.Error(t, s.ApplyHarness(t.Context(), "runtime", &Harness{ID: uuid.New(), Runtime: "kagent", Models: map[ModelPurpose]ModelReference{"unknown": {Name: "model", Namespace: "team"}}}))
}
