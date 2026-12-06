// Package conversations owns the operator's conversation and task contracts.
package conversations

import "time"

const (
	// PageSize bounds each normalized conversation/message window and provider page.
	PageSize = 30
	// HistoryLength bounds messages returned per task.
	HistoryLength = 100
	// TextLimit bounds operator-authored message input in bytes.
	TextLimit = 1 << 20
	// TranscriptTextLimit bounds displayed content per turn independently of input.
	TranscriptTextLimit = 16 << 20
	// PageTokenLimit bounds opaque provider cursors.
	PageTokenLimit = 4096
	// QuestionLimit bounds prompts answered in one correlated response.
	QuestionLimit = 32
	// QuestionIDLimit bounds an opaque question correlation value in bytes.
	QuestionIDLimit = 4096
	// RoleForeman identifies the operator-facing coordinator.
	RoleForeman = "foreman"
)

// Conversation identifies a retained agent conversation and its work relationship.
type Conversation struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Role       string     `json:"role"`
	WorkItemID string     `json:"work_item_id,omitempty"`
	CreatedAt  *time.Time `json:"created_at,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

// Collection is one bounded page of foreman conversations.
type Collection struct {
	Items            []Conversation `json:"items"`
	NextPageToken    string         `json:"next_page_token,omitempty"`
	RefreshPageToken string         `json:"refresh_page_token,omitempty"`
}

// Entry is a stable, ordered transcript entry; thought content is excluded.
type Entry struct {
	// ToolName is the normalized tool identity, empty when unavailable or not a tool.
	ToolName  string     `json:"tool_name,omitempty"`
	ID        string     `json:"id"`
	Role      string     `json:"role"`
	Kind      string     `json:"kind"`
	Text      string     `json:"text"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// Message retains a request's actual state and inspectable transcript entries.
type Message struct {
	Question         *QuestionRequest `json:"question,omitempty"`
	InputUnsupported bool             `json:"input_unsupported,omitempty"`
	ID               string           `json:"id"`
	ConversationID   string           `json:"conversation_id"`
	Status           string           `json:"status"`
	Entries          []Entry          `json:"entries"`
	ContentTruncated bool             `json:"content_truncated,omitempty"`
	ContentError     string           `json:"content_error,omitempty"`
	CreatedAt        *time.Time       `json:"created_at,omitempty"`
}

// History contains one page of requests, including a continuation cursor.
type History struct {
	ActiveMessages   []Message `json:"active_messages,omitempty"`
	ActiveIncomplete bool      `json:"active_incomplete,omitempty"`
	Messages         []Message `json:"messages"`
	NextPageToken    string    `json:"next_page_token,omitempty"`
	RefreshPageToken string    `json:"refresh_page_token,omitempty"`
}

// Detail joins conversation identity to one bounded page of message history.
type Detail struct {
	Conversation
	History
}

// SendRequest supplies a stable client request ID and optional reply target.
type SendRequest struct {
	Answer    *QuestionAnswer `json:"answer,omitempty"`
	RequestID string          `json:"request_id"`
	Text      string          `json:"text"`
	ReplyTo   string          `json:"in_reply_to,omitempty"`
}

// Event signals a canonical message change. Clients re-read history to reconcile it.
// Observation never owns or cancels the agent's execution.
type Event struct {
	MessageID string `json:"message_id"`
	Kind      string `json:"kind"`
}

const (
	// StatusSubmitted means the agent has queued the request.
	StatusSubmitted = "submitted"
	// StatusWorking means the agent is processing the request.
	StatusWorking = "working"
	// StatusInputRequired means the task needs a continuation from its caller.
	StatusInputRequired = "input_required"
	// StatusAuthRequired means the task needs authentication before continuing.
	StatusAuthRequired = "auth_required"
	// StatusCompleted means the task successfully finished.
	StatusCompleted = "completed"
	// StatusFailed means execution failed.
	StatusFailed = "failed"
	// StatusCanceled means the task reports cancellation.
	StatusCanceled = "canceled"
	// StatusRejected means the agent declined the request.
	StatusRejected = "rejected"
	// StatusUnknown preserves an unsupported or unavailable native state.
	StatusUnknown = "unspecified"
)

const (
	// NameLimit bounds an operator-authored conversation name in bytes.
	NameLimit = 16 << 10
	// EntryMessage identifies visible conversational text.
	EntryMessage = "message"
	// EntryArtifact identifies provider-published answer content.
	EntryArtifact = "artifact"
	// EntryTool identifies inspectable tool calls and results.
	EntryTool = "tool"
	// SpeakerUser identifies caller-authored transcript content.
	SpeakerUser = "user"
	// SpeakerSystem identifies Briquettes-generated conversation notices.
	SpeakerSystem = "system"
	// SpeakerAgent identifies agent-authored transcript content.
	SpeakerAgent = "agent"
	// SpeakerUnknown preserves an unsupported native sender without attribution.
	SpeakerUnknown = "unknown"
	// EventSnapshot requests a canonical snapshot after observation opens.
	EventSnapshot = "snapshot"
	// EventMessage reports a native task snapshot change.
	EventMessage = "message"
	// EventStatus reports a native task status change.
	EventStatus = "status"
	// EventArtifact reports a native artifact change.
	EventArtifact = "artifact"
)

// QuestionRequest carries an agent's correlated request for operator input.
type QuestionRequest struct {
	ID        string     `json:"id"`
	Questions []Question `json:"questions"`
}

// Question presents one prompt with optional suggested selections.
type Question struct {
	Text     string   `json:"text"`
	Choices  []string `json:"choices"`
	Multiple bool     `json:"multiple"`
}

// QuestionAnswer correlates positional selections to one pending request.
type QuestionAnswer struct {
	QuestionID string     `json:"question_id"`
	Answers    [][]string `json:"answers"`
}
