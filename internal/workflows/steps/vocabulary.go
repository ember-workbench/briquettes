package steps

import "strings"

const (
	// AgentTypePrefix identifies the namespace of agent step types.
	AgentTypePrefix = "agent."
	// ReferenceRequest selects request metadata in a workflow binding reference.
	ReferenceRequest = "request"
	// ReferenceInputs selects resolved workflow inputs in a binding reference.
	ReferenceInputs = "inputs"
	// ReferenceSteps selects a prior named step export in a binding reference.
	ReferenceSteps = "steps"
	// ReferenceIncoming selects the immediately preceding step exports in a binding reference.
	ReferenceIncoming = "incoming"
	// FieldWorkflow names the workflow identifier in request metadata references.
	FieldWorkflow = "workflow"
	// FieldOutcome names the business outcome in the common step result envelope.
	FieldOutcome = "outcome"
	// ValueKindString identifies the string workflow-input declaration kind.
	ValueKindString = "string"
)

// IsAgentType recognizes the namespace used by explicit agent step types.
// Registry validation separately rejects types that are not registered.
func IsAgentType(stepType string) bool {
	return strings.HasPrefix(stepType, AgentTypePrefix)
}
