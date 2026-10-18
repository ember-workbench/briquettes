package contracts

// AgentContext contains the prompt inputs explicitly bound by the workflow.
// It carries no private model/tool credentials.
type AgentContext struct {
	Instructions     string         `json:"instructions,omitempty"`
	InstructionFiles []string       `json:"instruction_files,omitempty"`
	Task             string         `json:"task"`
	IssueURL         string         `json:"issue_url,omitempty"`
	Feedback         string         `json:"feedback,omitempty"`
	Checkout         *WorkspaceID   `json:"checkout,omitempty"`
	Candidate        *CandidateRef  `json:"candidate,omitempty"`
	Checks           *CICheckReport `json:"checks,omitempty"`
	ResultContract   string         `json:"result_contract"`
}

type ImplementationInput struct {
	Invocation
	AgentContext
}
type AgentReviewInput struct {
	Invocation
	AgentContext
}
type ReportInput struct {
	Invocation
	AgentContext
}
type InvocationContext struct {
	InstructionFiles []InstructionFile
	Notes            string
	Workspace        string
	Visit, Attempt   int
	ResultContract   string
}

// InstructionFile is local prompt context, loaded from the worker's checkout.
type InstructionFile struct {
	Path    string
	Content string
}

type ImplementationResult struct {
	Outcome       string       `json:"outcome"`
	Summary       string       `json:"summary"`
	CommitMessage string       `json:"commit_message"`
	Candidate     CandidateRef `json:"candidate"`
}
type AgentReviewResult struct {
	Outcome  string `json:"outcome"`
	Summary  string `json:"summary"`
	Feedback string `json:"feedback"`
}
type ReportResult struct {
	Outcome string      `json:"outcome"`
	Summary string      `json:"summary"`
	Report  ArtifactRef `json:"report"`
}
