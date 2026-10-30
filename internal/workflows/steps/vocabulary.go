package steps

const (
	// OperationAgentRun identifies the common operation selected by agent-backed step contracts.
	OperationAgentRun = "agent.run"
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
