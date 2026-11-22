package kagent

import (
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/stretchr/testify/require"
)

func TestOrdinaryA2AResultsNeedNoSchemaMarker(t *testing.T) {
	for _, parts := range [][]*a2a.Part{
		{a2a.NewTextPart(`{"action":"complete","summary":"Done."}`)},
		{a2a.NewTextPart(`{"action":"complete",`), a2a.NewTextPart(`"summary":"Done."}`)},
		{a2a.NewDataPart(map[string]any{"action": "complete", "summary": "Done."})},
	} {
		task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, Artifacts: []*a2a.Artifact{{ID: "final", Parts: parts}}}
		body, err := resultFromTask(task)
		require.NoError(t, err)
		require.JSONEq(t, `{"action":"complete","summary":"Done."}`, string(body))
	}
}

func TestFinalAnswerExcludesToolsThoughtsAndEarlierProgress(t *testing.T) {
	thought := a2a.NewTextPart(`{"action":"complete","summary":"Thought only"}`)
	thought.Metadata = map[string]any{"kagent.dev/a2a/thought": true}
	tool := a2a.NewDataPart(map[string]any{"action": "complete", "summary": "Tool payload"})
	tool.Metadata = map[string]any{"kagent.dev/a2a/part-type": "function_response"}
	task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, Artifacts: []*a2a.Artifact{
		{ID: "progress", Parts: []*a2a.Part{a2a.NewTextPart("Working...")}, Metadata: map[string]any{"kagent.dev/a2a/timeline-position": "2026-11-14T01:00:00Z"}},
		{ID: "final", Parts: []*a2a.Part{a2a.NewTextPart(`{"summary":"Answer."}`)}, Metadata: map[string]any{"kagent.dev/a2a/timeline-position": "2026-11-14T01:00:03Z"}},
		{ID: "earlier", Parts: []*a2a.Part{a2a.NewTextPart("Earlier progress")}, Metadata: map[string]any{"kagent.dev/a2a/timeline-position": "2026-11-14T01:00:02Z"}},
		{ID: "tool", Parts: []*a2a.Part{tool, thought}},
	}}
	body, err := resultFromTask(task)
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"Answer."}`, string(body))
}

func TestMalformedFinalAnswerIsNotReplacedByEarlierJSON(t *testing.T) {
	task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, Artifacts: []*a2a.Artifact{
		{ID: "earlier", Parts: []*a2a.Part{a2a.NewTextPart(`{"summary":"Earlier"}`)}},
		{ID: "final", Parts: []*a2a.Part{a2a.NewTextPart("Not JSON")}},
	}}
	body, err := resultFromTask(task)
	require.NoError(t, err)
	require.Equal(t, "Not JSON", string(body))
}

func TestTerminalMessageCanCarryTheAnswer(t *testing.T) {
	task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateCompleted, Message: a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(`{"summary":"Answer."}`))}}
	body, err := resultFromTask(task)
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"Answer."}`, string(body))
}

func TestTaskHistoryCanCarryFinalAnswer(t *testing.T) {
	task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, History: []*a2a.Message{
		a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Question")),
		a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("A plain answer")),
	}}
	answer, err := resultFromTask(task)
	require.NoError(t, err)
	require.Equal(t, "A plain answer", string(answer))
}

func TestInterruptedPayloadUsesCurrentQuestion(t *testing.T) {
	task := &a2a.Task{Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired, Message: a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("Which branch?"))}, Artifacts: []*a2a.Artifact{{ID: "old", Parts: []*a2a.Part{a2a.NewTextPart("Old result")}}}}
	body, err := resultFromTask(task)
	require.NoError(t, err)
	require.Equal(t, "Which branch?", string(body))
}
