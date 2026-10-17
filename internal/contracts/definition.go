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

type InputDeclaration struct {
	Type        string  `json:"type"`
	Required    bool    `json:"required,omitempty"`
	Default     *string `json:"default,omitempty"`
	DefaultFrom string  `json:"default_from,omitempty"`
}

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

type Binding struct {
	From    string          `json:"from,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Default json.RawMessage `json:"default,omitempty"`
}

type StepPolicy struct {
	Timeout         string `json:"timeout,omitempty"`
	ScheduleTimeout string `json:"schedule_timeout,omitempty"`
	Attempts        int    `json:"attempts,omitempty"`
	MaxVisits       int    `json:"max_visits,omitempty"`
	OnLimit         string `json:"on_limit,omitempty"`
}

type PollPolicy struct {
	Outcome  string `json:"outcome"`
	Interval string `json:"interval"`
	Timeout  string `json:"timeout"`
}

type WorkerDescriptor struct {
	ID             string   `json:"id"`
	Queue          string   `json:"queue"`
	Revision       string   `json:"revision"`
	Operations     []string `json:"operations"`
	WorkspaceOwner string   `json:"workspace_owner,omitempty"`
	Personas       []string `json:"personas,omitempty"`
}

type PersonaDescriptor struct {
	ID               string   `json:"id"`
	Revision         string   `json:"revision"`
	Instructions     string   `json:"instructions,omitempty"`
	InstructionsFile string   `json:"instructions_file,omitempty"`
	ResultContracts  []string `json:"result_contracts"`
}
