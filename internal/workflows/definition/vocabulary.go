package definition

// WorkflowSchemaVersion is the supported workflow definition format.
const WorkflowSchemaVersion = 1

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

// TerminalRoutePrefix distinguishes a terminal outcome from another step.
const TerminalRoutePrefix = "end:"
