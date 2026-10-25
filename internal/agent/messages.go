package agent

import (
	"github.com/ember-workbench/briquettes/internal/agentconfig"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// AgentContext contains the prompt inputs explicitly bound by the workflow.
// It carries no private model/tool credentials.
type AgentContext struct {
	Runtime          *agentconfig.Runtime  `json:"agent_runtime,omitempty"`
	Instructions     string                `json:"instructions,omitempty"`
	InstructionFiles []string              `json:"instruction_files,omitempty"`
	TaskTitle        string                `json:"task_title"`
	TaskDescription  string                `json:"task_description,omitempty"`
	IssueURL         string                `json:"issue_url,omitempty"`
	Feedback         string                `json:"feedback,omitempty"`
	Repository       string                `json:"repository,omitempty"`
	BaseBranch       string                `json:"base_branch,omitempty"`
	WorkingBranch    string                `json:"working_branch,omitempty"`
	Candidate        *gitops.CandidateRef  `json:"candidate,omitempty"`
	Checks           *githubci.CheckReport `json:"checks,omitempty"`
	ResultContract   string                `json:"result_contract"`
}

type ImplementationInput struct {
	execution.Invocation
	Workspace workspace.ID `json:"workspace"`
	AgentContext
}
type AgentReviewInput struct {
	execution.Invocation
	Workspace workspace.ID `json:"workspace"`
	AgentContext
}
type ReportInput struct {
	execution.Invocation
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
// Path is repository-relative so prompt labels identify the resolved source.
type InstructionFile struct {
	Path    string
	Content string
}

type ImplementationResult struct {
	Outcome     string `json:"outcome"`
	Summary     string `json:"summary"`
	CommitTitle string `json:"commit_title"`
}
type AgentReviewResult struct {
	Outcome     string `json:"outcome"`
	Summary     string `json:"summary"`
	Feedback    string `json:"feedback"`
	CommitTitle string `json:"commit_title"`
}
type ReportResult struct {
	Outcome string       `json:"outcome"`
	Summary string       `json:"summary"`
	Report  artifact.Ref `json:"report"`
}

// Agent answer limits are independent fields, even where their current budgets match.
const (
	SummaryLimit        = 16 * 1024
	ReviewFeedbackLimit = 16 * 1024
)
