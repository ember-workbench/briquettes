package contracts

import "encoding/json"

const ConfiguredWorkflowName = "FactoryWorkflowV1"

type Execution struct {
	JobID      string                       `json:"job_id"`
	Definition Definition                   `json:"definition"`
	Inputs     map[string]string            `json:"inputs"`
	Workers    map[string]WorkerDescriptor  `json:"workers"`
	Personas   map[string]PersonaDescriptor `json:"personas"`
	Digest     string                       `json:"digest"`
}

type Invocation struct {
	JobID          string `json:"job_id"`
	StepID         string `json:"step_id"`
	Visit          int    `json:"visit"`
	WorkerID       string `json:"worker_id"`
	WorkerRevision string `json:"worker_revision"`
	WorkflowDigest string `json:"workflow_digest"`
}

func (i Invocation) GetInvocation() Invocation { return i }

type StepResult struct {
	Outcome string                     `json:"outcome"`
	Exports map[string]json.RawMessage `json:"exports"`
}

type BindingState struct {
	Inputs   map[string]string
	Incoming StepResult
	Outputs  map[string]StepResult
	Workers  map[string]WorkerDescriptor
	Personas map[string]PersonaDescriptor
}

type VisitResult struct {
	Invocation Invocation `json:"invocation"`
	Result     StepResult `json:"result"`
}

type ExecutionResult struct {
	Outcome string        `json:"outcome"`
	History []VisitResult `json:"history"`
}

type ExecutionProgress struct {
	Workflow string `json:"workflow"`
	Digest   string `json:"digest"`
	Step     string `json:"step"`
	Worker   string `json:"worker"`
	Persona  string `json:"persona,omitempty"`
	Visit    int    `json:"visit"`
	Stage    string `json:"stage"`
}

type WorkspaceID struct {
	JobID     string `json:"job_id"`
	PersonaID string `json:"persona_id"`
}

type ArtifactRef struct {
	ID        string `json:"id"`
	Digest    string `json:"digest"`
	MediaType string `json:"media_type"`
}
