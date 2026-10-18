package contracts

// Operation names are the public workflow vocabulary, independent of activity names.
const (
	// OperationCheckout initializes a coding branch or selects an exact candidate checkout.
	OperationCheckout = "git.checkout"
	// OperationCommit commits the worker-owned workspace.
	OperationCommit = "git.commit"
	// OperationPush publishes an exact candidate commit.
	OperationPush = "git.push"
	// OperationExportPatch exports a candidate patch as an artifact.
	OperationExportPatch = "patch.export"
	// OperationAgent invokes a typed implementation, review, or report handler.
	OperationAgent = "agent.run"
	// OperationCreatePR creates or reconciles a candidate pull request.
	OperationCreatePR = "github.pr.create"
	// OperationInspectCI inspects GitHub checks for an exact candidate commit.
	OperationInspectCI = "github.ci.inspect"
)

const (
	// ResultImplementation selects the agent contract that produces a committed candidate.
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
	// ReferenceRequest names the binding namespace for validated submission locators.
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
