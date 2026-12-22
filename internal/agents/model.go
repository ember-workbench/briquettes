package agents

import (
	"errors"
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
	EgressPolicies                                           []PolicyReference
	ID                                                       ID
	HarnessName, TemplateName                                string
	DesiredRevision, LatestSuccessfulRevision, WorkloadImage string
	Generation, ObservedGeneration                           int64
	Conditions                                               []Condition
	Warnings                                                 []string
}

// AgentTemplate describes reusable capabilities independent of a deployment.
type AgentTemplate struct {
	MCP                            []MCPBinding
	Subagents                      []Subagent
	SystemPrompt                   string
	PromptFrom                     *PromptReference
	PromptSources                  []PromptSource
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

// SandboxTemplate identifies a configured sandbox environment and its reported readiness.
type SandboxTemplate struct {
	ID        uuid.UUID
	Readiness Readiness
}

// Kind distinguishes resources that may share a deployed name.
type Kind string

const (
	// DiscoveryKind addresses the authorized namespace tool inventory.
	DiscoveryKind Kind = "MCPDiscovery"
	// AgentKind identifies deployed agents.
	AgentKind Kind = "Agent"
	// PolicyKind identifies explicit egress grants.
	PolicyKind Kind = "EgressPolicy"
	// LibraryKind identifies a labelled prompt library.
	LibraryKind Kind = "PromptLibrary"
	// ModelKind identifies provider model configurations.
	ModelKind Kind = "ModelConfig"
	// TemplateKind identifies named templates.
	TemplateKind Kind = "AgentTemplate"
	// HarnessKind identifies agent runtimes.
	HarnessKind Kind = "Harness"
	// SandboxTemplateKind identifies standalone sandbox environment definitions.
	SandboxTemplateKind Kind = "SandboxTemplate"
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

// PolicyReference names a declared grant. Non-native kinds stay unresolved.
type PolicyReference struct {
	Name, ExternalKind string
}

// Destination describes an allowed origin and the headers affected by its rules.
type Destination struct {
	Origin  string
	Headers []string
}

// EgressPolicy describes additional network access independently of Agent health.
type EgressPolicy struct {
	ID           uuid.UUID
	Destinations []Destination
}

func (a Agent) valid() bool {
	if uuid.UUID(a.ID) == uuid.Nil || a.HarnessName == "" {
		return false
	}
	seen := make(map[string]bool, len(a.EgressPolicies))
	for _, ref := range a.EgressPolicies {
		if ref.Name == "" || seen[ref.Name] {
			return false
		}
		seen[ref.Name] = true
	}
	return true
}

func (p EgressPolicy) validate() error {
	if p.ID == uuid.Nil {
		return errors.New("missing identity")
	}
	if len(p.Destinations) == 0 {
		return errors.New("missing destinations")
	}
	for _, dest := range p.Destinations {
		if dest.Origin == "" {
			return errors.New("missing origin")
		}
	}
	return nil
}

// PromptLibrary contains current text by key. Its identity is the namespace and name.
type PromptLibrary struct{ Entries map[string]string }

// PromptReference selects one library entry as a named template's system prompt.
type PromptReference struct{ Library, Key string }

// PromptSource declares a library available for includes, with an optional alias.
type PromptSource struct{ Name, Alias string }

func (t AgentTemplate) valid() bool {
	if t.ID == uuid.Nil || (t.Model != nil && !t.Model.valid()) {
		return false
	}
	if ref := t.PromptFrom; ref != nil && (ref.Library == "" || ref.Key == "" || t.SystemPrompt != "") {
		return false
	}
	for _, b := range t.MCP {
		if b.Namespace == "" || b.Name == "" || b.GroupKind == "" {
			return false
		}
	}
	for _, a := range t.Subagents {
		if a.Template == "" || a.Alias == "" || a.Mode == "" {
			return false
		}
	}
	seen := make(map[string]bool, len(t.PromptSources))
	for _, source := range t.PromptSources {
		if source.Name == "" || seen[source.Name] {
			return false
		}
		seen[source.Name] = true
	}
	return true
}

// MCPServer identifies an advertised endpoint in the catalogue namespace.
type MCPServer struct {
	GroupKind, Name string
	Tools           []MCPTool
}

// MCPTool describes one advertisement, independent of configured access.
type MCPTool struct{ Name, Description string }

// MCPBinding selects tools by name. An empty selection includes future tools.
type MCPBinding struct {
	Namespace, GroupKind, Name string
	Tools                      []string
	RequireApproval            bool
}

// Subagent exposes a named template under a local alias.
type Subagent struct{ Alias, Template, Mode string }

func (s MCPServer) valid() bool {
	if s.GroupKind == "" || s.Name == "" {
		return false
	}
	for _, tool := range s.Tools {
		if tool.Name == "" {
			return false
		}
	}
	return true
}
