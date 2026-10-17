package contracts

import "encoding/json"

// Execution is the resolved start input recorded in Temporal history. Its digest
// covers the definition, inputs, and selected public worker/persona descriptors;
// workers receive explicit operation inputs derived from this snapshot.
type Execution struct {
	JobID      string                       `json:"job_id"`
	Definition Definition                   `json:"definition"`
	Inputs     map[string]string            `json:"inputs"`
	Workers    map[string]WorkerDescriptor  `json:"workers"`
	Personas   map[string]PersonaDescriptor `json:"personas"`
	Digest     string                       `json:"digest"`
}

// Invocation identifies a logical step visit across retries. An activity attempt
// is deliberately absent: retrying must address the same receipts and Git intent.
type Invocation struct {
	JobID          string `json:"job_id"`
	StepID         string `json:"step_id"`
	Visit          int    `json:"visit"`
	WorkerID       string `json:"worker_id"`
	WorkerRevision string `json:"worker_revision"`
	WorkflowDigest string `json:"workflow_digest"`
}

func (i Invocation) GetInvocation() Invocation { return i }

// StepResult is the validated operation output used for routing and bindings.
// Exports contain only the fields declared by that operation’s fixed contract.
type StepResult struct {
	Outcome string                     `json:"outcome"`
	Exports map[string]json.RawMessage `json:"exports"`
}

// BindingState contains values visible to the interpreter. Incoming follows the
// most recent edge; Outputs keeps the latest completed visit for each named step.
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

// ExecutionResult records the terminal business outcome and completed step visits.
// Activity attempts and pending polls are recorded in Temporal history instead.
type ExecutionResult struct {
	Outcome string        `json:"outcome"`
	History []VisitResult `json:"history"`
}

// ExecutionProgress is a workflow query projection, separate from durable results.
// A running job can be waiting on a queue, an activity, or a polling timer.
type ExecutionProgress struct {
	Workflow string `json:"workflow"`
	Digest   string `json:"digest"`
	Step     string `json:"step"`
	Worker   string `json:"worker"`
	Persona  string `json:"persona,omitempty"`
	Visit    int    `json:"visit"`
	Stage    string `json:"stage"`
}

// WorkspaceID selects persistent files by job and persona, never by activity
// attempt or pod name. Different personas must have separate storage ownership.
type WorkspaceID struct {
	JobID     string `json:"job_id"`
	PersonaID string `json:"persona_id"`
}

// ArtifactRef names bytes in a job’s artifact store without exposing a local path.
// Consumers need access to that store; a reference alone does not transfer bytes.
type ArtifactRef struct {
	ID        string `json:"id"`
	Digest    string `json:"digest"`
	MediaType string `json:"media_type"`
}
