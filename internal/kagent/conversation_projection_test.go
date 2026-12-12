package kagent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/stretchr/testify/require"
)

func TestConversationProjectionOmitsInternalNotices(t *testing.T) {
	t.Parallel()
	input := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Please finish"))
	input.ID = "input"
	notice := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Sandbox ready"))
	notice.ID = "notice"
	notice.Metadata = map[string]any{"briquettes/speaker": "system"}
	got, err := conversationTask(&a2a.Task{ID: "task", ContextID: "session", History: []*a2a.Message{input, notice}})
	require.NoError(t, err)
	require.Len(t, got.Entries, 1)
	require.Equal(t, "user", got.Entries[0].Role)
	require.Equal(t, "Please finish", got.Entries[0].Text)
}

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

func TestConversationProjectionNormalizesToolNames(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		part *a2a.Part
		want string
	}{
		{
			name: "call", want: "br_sandbox_bash",
			part: ka.NewToolCallPart("call", "br_sandbox_bash", map[string]any{"name": "argument identity"}),
		},
		{
			name: "result", want: "br_sandbox_bash",
			part: ka.NewToolResultPart("call", "br_sandbox_bash", map[string]any{"name": "output identity"}),
		},
		{
			name: "padded call", want: "read_skill",
			part: ka.NewToolCallPart("call", " \tread_skill\n", map[string]any{}),
		},
		{
			name: "padded result", want: "read_skill",
			part: ka.NewToolResultPart("call", " \tread_skill\n", map[string]any{}),
		},
		{
			name: "blank", part: ka.NewToolCallPart("call", " \t\n", map[string]any{}),
		},
		{
			name: "empty", part: ka.NewToolResultPart("call", "", map[string]any{}),
		},
		{
			name: "ordinary data is not tool activity",
			part: a2a.NewDataPart(map[string]any{"name": "not a tool"}),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw := &a2a.Task{
				ID: "task", ContextID: "session",
				Artifacts: []*a2a.Artifact{{ID: "activity", Parts: []*a2a.Part{test.part}}},
			}
			got, err := conversationTask(raw)
			require.NoError(t, err)
			require.Len(t, got.Entries, 1)
			require.Equal(t, test.want, got.Entries[0].ToolName)
			encoded, err := json.MarshalIndent(test.part.Data(), "", "  ")
			require.NoError(t, err)
			require.Equal(t, string(encoded), got.Entries[0].Text)
		})
	}
}

func TestConversationProjectionOmitsUnavailableToolNames(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		data map[string]any
	}{
		{name: "missing", data: map[string]any{"args": map[string]any{"name": "argument identity"}}},
		{name: "null", data: map[string]any{"name": nil}},
		{name: "number", data: map[string]any{"name": 42}},
		{name: "object", data: map[string]any{"name": map[string]any{"name": "nested identity"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			part := a2a.NewDataPart(test.data)
			part.Metadata = map[string]any{ka.PartTypeMetadataKey: string(ka.ToolCallKind)}
			raw := &a2a.Task{
				ID: "task", ContextID: "session",
				Artifacts: []*a2a.Artifact{{ID: "activity", Parts: []*a2a.Part{part}}},
			}
			got, err := conversationTask(raw)
			require.NoError(t, err)
			require.Len(t, got.Entries, 1)
			require.Equal(t, "tool", got.Entries[0].Kind)
			require.Empty(t, got.Entries[0].ToolName)
		})
	}
}

func TestConversationProjectionKeepsToolNameWhenPayloadIsTruncated(t *testing.T) {
	t.Parallel()
	part := ka.NewToolResultPart("call", "read_skill", map[string]any{"output": strings.Repeat("x", 100)})
	raw := &a2a.Task{
		ID: "task", ContextID: "session",
		Artifacts: []*a2a.Artifact{{ID: "activity", Parts: []*a2a.Part{part}}},
	}
	got, err := conversationTaskLimit(raw, 20)
	require.NoError(t, err)
	require.True(t, got.ContentTruncated)
	require.Len(t, got.Entries, 1)
	require.Equal(t, "read_skill", got.Entries[0].ToolName)
	require.False(t, json.Valid([]byte(got.Entries[0].Text)))
}
