package orchestrator

const (
	// WorkflowName is the registered Temporal wire name for graph execution.
	WorkflowName = "FactoryWorkflowV1"
	// TaskQueue is the Temporal queue polled by the graph orchestrator.
	TaskQueue = "factory-orchestrator"
	// StatusQuery is the Temporal query name used to read live execution progress.
	StatusQuery = "status"
	// VisitLimitErrorType classifies workflow failure caused by exhausting a configured visit limit.
	VisitLimitErrorType = "StepVisitLimitExceeded"
)
