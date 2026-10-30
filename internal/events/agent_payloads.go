package events

import "encoding/json"

const (
	// ThreadStarted identifies a native agent conversation start.
	ThreadStarted = "thread.started"
	// TurnStarted identifies a native agent turn start.
	TurnStarted = "turn.started"
	// TurnCompleted identifies a successfully finished native agent turn.
	TurnCompleted = "turn.completed"
	// TurnFailed identifies a failed native agent turn.
	TurnFailed = "turn.failed"
	// AgentError identifies an agent-provided error record.
	AgentError          = "error"
	normalizedMessage   = "message"
	normalizedCommand   = "command"
	normalizedFiles     = "files"
	normalizedTool      = "tool"
	normalizedReasoning = "reasoning"
	normalizedSearch    = "search"
	normalizedPlan      = "plan"
	itemPhaseStarted    = "started"
	itemPhaseUpdated    = "updated"
	itemPhaseCompleted  = "completed"
)

// ItemPayload is the provider-independent payload consumed by event clients.
// Provider envelopes remain exclusively in immutable source records.
type ItemPayload[T any] struct {
	Item T `json:"item"`
}

// MessageItem contains the normalized text of one agent message.
type MessageItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// CommandItem contains observed command output, lifecycle status and an optional exit code.
type CommandItem struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	Output   string `json:"output"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Status   string `json:"status"`
}

// FileChange identifies a changed path and the provider-reported change kind.
type FileChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// FilesItem groups file changes under one provider item identity.
type FilesItem struct {
	ID      string       `json:"id"`
	Changes []FileChange `json:"changes"`
	Status  string       `json:"status"`
}

// ToolItem contains normalized tool input/output and the observed error/status flags.
type ToolItem struct {
	ID      string          `json:"id"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Output  json.RawMessage `json:"output,omitempty"`
	IsError bool            `json:"is_error"`
	Status  string          `json:"status"`
}

// SearchItem contains an agent's observed search query.
type SearchItem struct {
	ID    string `json:"id"`
	Query string `json:"query"`
}

// PlanEntry records one plan item and its observed completion flag.
type PlanEntry struct {
	Text      string `json:"text"`
	Completed bool   `json:"completed"`
}

// PlanItem groups the current entries of an agent's plan.
type PlanItem struct {
	ID    string      `json:"id"`
	Items []PlanEntry `json:"items"`
}

// ErrorPayload contains a normalized agent error message.
type ErrorPayload struct {
	Message string `json:"message"`
}

func payloadEvent(kind string, payload any) (Event, error) {
	data, err := json.Marshal(payload)
	return Event{Type: kind, Payload: data}, err
}
func itemEvent[T any](kind, phase string, item T) (Event, error) {
	return payloadEvent(kind+"."+phase, ItemPayload[T]{Item: item})
}
