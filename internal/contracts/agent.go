package contracts

// AgentContext contains the prompt inputs explicitly bound by the workflow.
// It includes public persona instructions but no private model/tool credentials.
type AgentContext struct {
	PersonaInstructions string         `json:"persona_instructions"`
	Instructions        string         `json:"instructions,omitempty"`
	InstructionFiles    []string       `json:"instruction_files,omitempty"`
	Task                string         `json:"task"`
	IssueURL            string         `json:"issue_url,omitempty"`
	Feedback            string         `json:"feedback,omitempty"`
	Checkout            *WorkspaceID   `json:"checkout,omitempty"`
	Candidate           *CandidateRef  `json:"candidate,omitempty"`
	Checks              *CICheckReport `json:"checks,omitempty"`
	ResultContract      string         `json:"result_contract"`
}

// AgentIdentity must match the persona loaded by the executing worker. A task
// cannot switch personas by changing its prompt text.
type AgentIdentity struct {
	PersonaID       string `json:"persona_id"`
	PersonaRevision string `json:"persona_revision"`
}
type ImplementationInput struct {
	Invocation
	AgentIdentity
	AgentContext
}
type AgentReviewInput struct {
	Invocation
	AgentIdentity
	AgentContext
}
type ReportInput struct {
	Invocation
	AgentIdentity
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
