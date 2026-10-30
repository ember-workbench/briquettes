package events

// Worker source formats share their meaning with the normalized lifecycle event.
const (
	SessionStarted    = "session.started"
	SessionContext    = "session.context"
	OutputChunk       = "output.chunk"
	ProcessExited     = "process.exited"
	ResponseReceived  = "response.received"
	ResponseAccepted  = "response.accepted"
	SessionFinished   = "session.finished"
	StreamsCompleted  = "streams.completed"
	CaptureDegraded   = "capture.degraded"
	UsageReported     = "usage.reported"
	StateAccepted     = "accepted"
	StateRejected     = "rejected"
	StateExited       = "exited"
	ModelExplicit     = "explicit"
	ModelDefault      = "default"
	ModelUnknown      = "unknown"
	StreamStdout      = "stdout"
	StreamStderr      = "stderr"
	EncodingBase64    = "base64"
	CodexJSONL        = "codex.exec.jsonl"
	CodexVersion      = "0.162.1"
	ClaudeJSONL       = "claude.stream-json"
	ClaudeVersion     = "2.1.287"
	UsageScopeTurn    = "turn"
	UsageScopeSession = "session"
	EventPayloadLimit = 64 << 10
)

// SessionStart records the requested model/runtime identity at the start of capture.
type SessionStart struct {
	Model Model `json:"model"`
}

// ProcessExit records the native process exit status and optional failure text.
type ProcessExit struct {
	ExitCode *int   `json:"exit_code,omitempty"`
	Error    string `json:"error,omitempty"`
	Canceled bool   `json:"canceled"`
}

// Acceptance records whether the owning step accepted the agent response.
type Acceptance struct {
	Accepted   bool   `json:"accepted"`
	Diagnostic string `json:"diagnostic,omitempty"`
}

// SessionEnd records capture completeness and any terminal diagnostic.
type SessionEnd struct {
	CaptureComplete bool   `json:"capture_complete"`
	Diagnostic      string `json:"diagnostic,omitempty"`
}

// UsageReport associates token usage with its reported turn or session scope.
type UsageReport struct {
	Scope string `json:"scope"`
	Usage Usage  `json:"usage"`
}
