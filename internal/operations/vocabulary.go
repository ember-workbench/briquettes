package operations

const (
	// ReferenceRequest names the binding namespace for execution request identity.
	ReferenceRequest = "request"
	// ReferenceInputs names the binding namespace for workflow-declared inputs.
	ReferenceInputs = "inputs"
	// ReferenceSteps names the binding namespace for named step outputs.
	ReferenceSteps = "steps"
	// ReferenceIncoming names the binding namespace for the preceding step result.
	ReferenceIncoming = "incoming"
	// FieldRepository names the canonical repository URL field.
	FieldRepository = "repository"
	// FieldBaseBranch names the requested base branch field.
	FieldBaseBranch = "base_branch"
	// FieldWorkflow names the selected workflow field.
	FieldWorkflow = "workflow"
	// FieldTask names the task parameter accepted by agent operations.
	FieldTask = "task"
	// FieldWorkingBranch names the publication branch bound by code-producing steps.
	FieldWorkingBranch = "working_branch"
	// FieldCommitMessage names the proposed message consumed by mechanical commit.
	FieldCommitMessage        = "commit_message"
	FieldCandidate            = "candidate"
	FieldChecks               = "checks"
	FieldFeedback             = "feedback"
	FieldSummary              = "summary"
	FieldOutcome              = "outcome"
	FieldResultContract       = "result_contract"
	FieldInstructions         = "instructions"
	FieldInstructionFiles     = "instruction_files"
	FieldIssueURL             = "issue_url"
	FieldTitle                = "title"
	FieldBody                 = "body"
	FieldURL                  = "url"
	FieldReport               = "report"
	ValueKindString           = "string"
	ValueKindCandidate        = "candidate"
	ValueKindChecks           = "checks"
	ValueKindArtifact         = "artifact"
	ValueKindInstructionFiles = "instruction_files"
)
