package orchestrator

const (
	WorkflowName              = "FactoryWorkflowV1"
	TaskQueue                 = "factory-orchestrator"
	StatusQuery               = "status"
	VisitLimitErrorType       = "StepVisitLimitExceeded"
	visitLimitFailureChangeID = "fail-on-step-visit-limit"
	visitLimitFailureVersion  = 1
)
