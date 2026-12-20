package agents

import (
	"time"

	"github.com/google/uuid"
)

// ID identifies an Agent across observations and archival.
type ID uuid.UUID

// Condition is an independent health signal reported by a resource.
type Condition struct {
	Type, Status, Reason, Message string
	ObservedGeneration            int64
	LastTransitionTime            time.Time
}

// Agent captures deployment identity and preparation status, independently of assignments.
type Agent struct {
	ID                                                       ID
	HarnessName, TemplateName                                string
	DesiredRevision, LatestSuccessfulRevision, WorkloadImage string
	ObservedGeneration                                       int64
	Conditions                                               []Condition
	Warnings                                                 []string
}

// AgentTemplate describes reusable capabilities independent of a deployment.
type AgentTemplate struct {
	Model                          *ModelReference
	ID                             uuid.UUID
	Description                    string
	Skills                         []string
	StructuredOutput, StrictOutput bool
}

// Harness describes the runtime selected by an Agent.
type Harness struct {
	Models                 map[ModelPurpose]ModelReference
	ID                     uuid.UUID
	Runtime, WorkloadImage string
}

// Kind distinguishes resources that may share a deployed name.
type Kind string

const (
	// AgentKind identifies deployed agents.
	AgentKind Kind = "Agent"
	// ModelKind identifies provider model configurations.
	ModelKind Kind = "ModelConfig"
	// TemplateKind identifies named templates.
	TemplateKind Kind = "AgentTemplate"
	// HarnessKind identifies agent runtimes.
	HarnessKind Kind = "Harness"
)

// Key addresses the current occupant of a name within one namespace.
type Key struct {
	Kind Kind
	Name string
}

// ModelConfig holds the public identity and health of a configured model.
type ModelConfig struct {
	ID                 uuid.UUID
	Provider, Model    string
	ObservedGeneration int64
	Conditions         []Condition
}

// ModelReference retains a declared target even when outside the catalogue.
// ExternalKind is empty for a native model configuration.
type ModelReference struct {
	Namespace, Name, ExternalKind string
}

// ModelPurpose distinguishes independent model selections on a Harness.
type ModelPurpose string

const (
	// MemoryModel supplies the Harness memory service.
	MemoryModel ModelPurpose = "memory"
	// SummarizerModel supplies context compaction.
	SummarizerModel ModelPurpose = "summarizer"
)

func (m ModelReference) valid() bool { return m.Namespace != "" && m.Name != "" }

func (h Harness) valid() bool {
	if h.ID == uuid.Nil || h.Runtime == "" {
		return false
	}
	for purpose, ref := range h.Models {
		if (purpose != MemoryModel && purpose != SummarizerModel) || !ref.valid() {
			return false
		}
	}
	return true
}
