package contracts

// Operation names are the public workflow vocabulary, independent of activity names.
const (
	// OperationAgent invokes a typed implementation, review, or report handler.
	OperationAgent = "agent.run"
	// OperationCreatePR creates or reconciles a candidate pull request.
	OperationCreatePR = "github.pr.create"
	// OperationInspectCI inspects GitHub checks for an exact candidate commit.
	OperationInspectCI = "github.ci.inspect"
)

const (
	// ResultImplementation selects editing with automatic commit and publication.
	ResultImplementation = "implementation"
	// ResultReview selects the agent contract that returns a candidate review decision.
	ResultReview = "review"
	// ResultReport selects the agent contract that publishes a report artifact.
	ResultReport = "report"
)

// Repository conventions are shared by submission loading and agent instruction loading.
const (
	// ProjectDirectory names the repository-owned briquettes configuration root.
	ProjectDirectory = ".midnight"
	// WorkflowDirectory contains repository-owned workflow definitions.
	WorkflowDirectory = ProjectDirectory + "/workflows"
	// InstructionDirectory contains project instructions read by agent activities.
	InstructionDirectory = ProjectDirectory + "/instructions"
	// WorkflowExtension is the required extension for repository workflow definitions.
	WorkflowExtension = ".yaml"
)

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
	FieldCommitMessage = "commit_message"
)

const (
	// InputTypeString declares a free-text workflow input.
	InputTypeString = "string"
	// InputTypeURL declares an absolute HTTP or HTTPS URL input.
	InputTypeURL = "url"
	// InputTypeRepositoryURL declares a canonical GitHub HTTPS repository input.
	InputTypeRepositoryURL = "repository_url"
	// InputTypeGitBranch declares a valid Git branch name input.
	InputTypeGitBranch = "git_branch"
)

// CommitMessageLimit bounds agent-proposed and mechanically accepted messages.
const CommitMessageLimit = 8 * 1024

// InternalStepPrefix reserves receipt identities for built-in completion activities.
const InternalStepPrefix = "internal-"

// Field names describe operation payloads; value kinds describe their JSON shapes.
// They remain separate concepts even where their wire spellings happen to match.
const (
	FieldCandidate        = "candidate"
	FieldChecks           = "checks"
	FieldFeedback         = "feedback"
	FieldSummary          = "summary"
	FieldOutcome          = "outcome"
	FieldResultContract   = "result_contract"
	FieldInstructions     = "instructions"
	FieldInstructionFiles = "instruction_files"
	FieldIssueURL         = "issue_url"
	FieldTitle            = "title"
	FieldBody             = "body"
	FieldURL              = "url"
	FieldReport           = "report"
	FieldEvent            = "event"
	FieldRequiredJobs     = "required_jobs"
)

const (
	ValueKindString           = "string"
	ValueKindStrings          = "strings"
	ValueKindCandidate        = "candidate"
	ValueKindChecks           = "checks"
	ValueKindArtifact         = "artifact"
	ValueKindInstructionFiles = "instruction_files"
)

// Operation outcomes are the public values available to workflow routes.
const (
	OutcomeCompleted              = "completed"
	ReviewOutcomeApproved         = "approved"
	ReviewOutcomeChangesRequested = "changes_requested"
	CIOutcomePending              = "pending"
	CIOutcomePassed               = "passed"
	CIOutcomeFailed               = "failed"
)

// Progress stages describe execution, independently of operation outcomes.
const (
	ProgressStageQueued    = "queued"
	ProgressStageRunning   = "running"
	ProgressStageFailed    = "failed"
	ProgressStageCompleted = "completed"
)

const TerminalRoutePrefix = "end:"
