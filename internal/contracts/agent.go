package contracts

type AgentContext struct {
	PersonaInstructions string         `json:"persona_instructions"`
	Instructions        string         `json:"instructions"`
	Task                string         `json:"task"`
	IssueURL            string         `json:"issue_url,omitempty"`
	Feedback            string         `json:"feedback,omitempty"`
	Candidate           *CandidateRef  `json:"candidate,omitempty"`
	Checks              *CICheckReport `json:"checks,omitempty"`
	ResultContract      string         `json:"result_contract"`
}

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
	Notes          string
	Workspace      string
	Visit, Attempt int
	ResultContract string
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
