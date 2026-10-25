package definition

import (
	"github.com/ember-workbench/briquettes/internal/agentconfig"
	"github.com/ember-workbench/briquettes/internal/operations"
)

// Definition is the public, serializable workflow configuration validated by
// this package before it becomes a frozen execution.
type Definition struct {
	SchemaVersion int                         `json:"schema_version"`
	Name          string                      `json:"name"`
	Description   string                      `json:"description,omitempty"`
	Start         string                      `json:"start"`
	Outcomes      []string                    `json:"outcomes"`
	Inputs        map[string]InputDeclaration `json:"inputs,omitempty"`
	Defaults      StepPolicy                  `json:"defaults"`
	Steps         []Step                      `json:"steps"`
}

// InputDeclaration limits accepted job inputs and their defaults. DefaultFrom is
// part of the serialized schema, but computed defaults are currently rejected.
type InputDeclaration struct {
	Description string  `json:"description,omitempty"`
	Type        string  `json:"type"`
	Required    bool    `json:"required,omitempty"`
	Default     *string `json:"default,omitempty"`
	DefaultFrom string  `json:"default_from,omitempty"`
}

// Step selects an operation and worker, binds its inputs, and routes each allowed
// outcome. Graph execution is serial.
type Step struct {
	Agent     *agentconfig.Settings         `json:"agent,omitempty"`
	ID        string                        `json:"id"`
	Operation string                        `json:"operation"`
	Worker    string                        `json:"worker"`
	With      map[string]operations.Binding `json:"with,omitempty"`
	Routes    map[string]string             `json:"routes"`
	Poll      *PollPolicy                   `json:"poll,omitempty"`
	StepPolicy
}

// StepPolicy separates infrastructure retries (Attempts) from graph revisits
// (MaxVisits). OnLimit names the diagnostic terminal outcome for visit-limit
// failure; it is not another retry or a successful route on newly executing code.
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
	Agent          *agentconfig.Worker `json:"agent,omitempty"`
	ID             string              `json:"id"`
	Queue          string              `json:"queue"`
	Revision       string              `json:"revision"`
	Operations     []string            `json:"operations"`
	WorkspaceOwner string              `json:"workspace_owner,omitempty"`
}
