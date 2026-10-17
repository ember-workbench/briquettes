package contracts

import "encoding/json"

// Definition is the public, serializable workflow contract. YAML decoding and
// deployment configuration stay outside this package.
type Definition struct {
	SchemaVersion int                         `json:"schema_version"`
	Name          string                      `json:"name"`
	Start         string                      `json:"start"`
	Outcomes      []string                    `json:"outcomes"`
	Inputs        map[string]InputDeclaration `json:"inputs,omitempty"`
	Defaults      StepPolicy                  `json:"defaults"`
	Steps         []Step                      `json:"steps"`
}

// InputDeclaration limits accepted job inputs and their defaults. DefaultFrom
// names a supported computed default; it is not an arbitrary expression.
type InputDeclaration struct {
	Type        string  `json:"type"`
	Required    bool    `json:"required,omitempty"`
	Default     *string `json:"default,omitempty"`
	DefaultFrom string  `json:"default_from,omitempty"`
}

// Step selects an operation and worker, binds its inputs, and routes each allowed
// outcome. Persona is used only by agent operations; graph execution is serial.
type Step struct {
	ID        string             `json:"id"`
	Operation string             `json:"operation"`
	Worker    string             `json:"worker"`
	Persona   string             `json:"persona,omitempty"`
	With      map[string]Binding `json:"with,omitempty"`
	Routes    map[string]string  `json:"routes"`
	Poll      *PollPolicy        `json:"poll,omitempty"`
	StepPolicy
}

// Binding supplies either a literal Value or a reference From the execution state.
// Default is a fallback for an unavailable reference, not for an empty value.
type Binding struct {
	From    string          `json:"from,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Default json.RawMessage `json:"default,omitempty"`
}

// StepPolicy separates infrastructure retries (Attempts) from graph revisits
// (MaxVisits). OnLimit is a configured terminal route, not another retry.
type StepPolicy struct {
	Timeout         string `json:"timeout,omitempty"`
	ScheduleTimeout string `json:"schedule_timeout,omitempty"`
	Attempts        int    `json:"attempts,omitempty"`
	MaxVisits       int    `json:"max_visits,omitempty"`
	OnLimit         string `json:"on_limit,omitempty"`
}

// PollPolicy repeats inspection after a matching outcome using durable Temporal
// timers. Polls stay within the same step visit and share one overall deadline.
type PollPolicy struct {
	Outcome  string `json:"outcome"`
	Interval string `json:"interval"`
	Timeout  string `json:"timeout"`
}

// WorkerDescriptor advertises a deployment’s queue, revision, and operations.
// It carries public routing metadata; actual credentials and tools stay private.
type WorkerDescriptor struct {
	ID             string   `json:"id"`
	Queue          string   `json:"queue"`
	Revision       string   `json:"revision"`
	Operations     []string `json:"operations"`
	WorkspaceOwner string   `json:"workspace_owner,omitempty"`
	Personas       []string `json:"personas,omitempty"`
}

// PersonaDescriptor supplies public instructions and permitted agent result
// contracts. The catalog embeds instruction-file contents before freezing a job.
type PersonaDescriptor struct {
	ID               string   `json:"id"`
	Revision         string   `json:"revision"`
	Instructions     string   `json:"instructions,omitempty"`
	InstructionsFile string   `json:"instructions_file,omitempty"`
	ResultContracts  []string `json:"result_contracts"`
}
