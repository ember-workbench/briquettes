package history

import "encoding/json"

const (
	ThreadStarted       = "thread.started"
	TurnStarted         = "turn.started"
	TurnCompleted       = "turn.completed"
	TurnFailed          = "turn.failed"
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

// ItemPayload is the provider-independent payload consumed by history clients.
// Provider envelopes remain exclusively in immutable source records.
type ItemPayload[T any] struct {
	Item T `json:"item"`
}
type MessageItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type CommandItem struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	Output   string `json:"output"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Status   string `json:"status"`
}
type FileChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}
type FilesItem struct {
	ID      string       `json:"id"`
	Changes []FileChange `json:"changes"`
	Status  string       `json:"status"`
}
type ToolItem struct {
	ID      string          `json:"id"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Output  json.RawMessage `json:"output,omitempty"`
	IsError bool            `json:"is_error"`
	Status  string          `json:"status"`
}
type SearchItem struct {
	ID    string `json:"id"`
	Query string `json:"query"`
}
type PlanEntry struct {
	Text      string `json:"text"`
	Completed bool   `json:"completed"`
}
type PlanItem struct {
	ID    string      `json:"id"`
	Items []PlanEntry `json:"items"`
}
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
