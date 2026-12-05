package kagent

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/stretchr/testify/require"
)

func TestConversationProjectionKeepsLargeToolOutputAndLaterActivity(t *testing.T) {
	t.Parallel()
	stamp := time.Date(2026, 12, 4, 23, 40, 0, 0, time.UTC)
	input := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Run the tests"))
	input.ID = "input"
	ka.SetTimelinePosition(input, stamp)
	tool := &a2a.Artifact{ID: "tool", Parts: []*a2a.Part{ka.NewToolResultPart("call", "read_skill", map[string]any{"output": strings.Repeat("x", 2<<20)})}}
	ka.SetTimelinePosition(tool, stamp.Add(time.Second))
	progress := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("Tests are compiling."))
	progress.ID = "progress"
	ka.SetTimelinePosition(progress, stamp.Add(2*time.Second))
	raw := &a2a.Task{ID: "task", ContextID: "session", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}, History: []*a2a.Message{input, progress}, Artifacts: []*a2a.Artifact{tool}}

	got, err := conversationTask(raw)
	require.NoError(t, err)
	require.False(t, got.ContentTruncated)
	require.Len(t, got.Entries, 3)
	require.Contains(t, got.Entries[1].Text, strings.Repeat("x", 2<<20))
	require.Equal(t, "progress", got.Entries[2].ID)
	require.Equal(t, "Tests are compiling.", got.Entries[2].Text)
}

func TestConversationProjectionPreservesUTF8AtDisplayLimit(t *testing.T) {
	t.Parallel()
	message := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(strings.Repeat("界", (16<<20)/3+1)))
	message.ID = "answer"
	raw := &a2a.Task{ID: "task", ContextID: "session", History: []*a2a.Message{message}}
	got, err := conversationTask(raw)
	require.NoError(t, err)
	require.True(t, got.ContentTruncated)
	require.Len(t, got.Entries[0].Text, (16<<20)-1)
	require.True(t, utf8.ValidString(got.Entries[0].Text))
}
