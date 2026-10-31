package review

import (
	"context"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// AgentContext contains the work description and resolved settings used to build this step's prompt.
type AgentContext struct {
	Runtime         *agentconfig.Runtime    `json:"agent_runtime,omitempty"`
	Instructions    string                  `json:"instructions,omitempty"`
	TaskTitle       string                  `json:"task_title"`
	TaskDescription string                  `json:"task_description,omitempty"`
	IssueURL        string                  `json:"issue_url,omitempty"`
	Candidate       *codevisit.CandidateRef `json:"candidate,omitempty"`
	Checks          *githubci.CheckReport   `json:"checks,omitempty"`
}

// Input carries typed review inputs, invocation identity and the caller's workspace reference.
type Input struct {
	steps.Invocation
	AgentContext
	Workspace    workspace.ID `json:"workspace"`
	Conversation string       `json:"conversation,omitempty"`
}

// Result contains the accepted agent answer before any separately scheduled Git publication.
type Result struct {
	Workspace   workspace.ID `json:"workspace"`
	Outcome     string       `json:"outcome"`
	Summary     string       `json:"summary"`
	CommitTitle string       `json:"commit_title"`
	Feedback    string       `json:"feedback"`
}

// ReceiptStore loads and saves results under the exact invocation and input digest.
type ReceiptStore interface {
	LoadReceipt(context.Context, steps.Invocation, string, any) (bool, error)
	SaveReceipt(context.Context, steps.Invocation, string, any) error
}

// CheckoutVerifier checks that the leased checkout still matches the prepared candidate.
type CheckoutVerifier interface {
	VerifyCheckout(context.Context, codevisit.CandidateRef, *workspace.Lease) error
	CurrentCandidate(context.Context, *workspace.Lease) (codevisit.CandidateRef, error)
}

// Activities owns review activity dependencies and workspace/receipt handling.
type Activities struct {
	Agent      *agentinvocation.Briquettes
	Workspaces *workspace.Manager
	Receipts   ReceiptStore
	Checkouts  CheckoutVerifier
}

// ActivityName is the Temporal wire name for this step's agent activity.
const ActivityName = "ReviewV1"

// OutcomeCompleted identifies a successful completion outcome.
const OutcomeCompleted = "completed"

// OutcomeApproved identifies a review that approves the inspected candidate.
const OutcomeApproved = "approved"

// OutcomeChangesRequested identifies a review that requires actionable revision feedback.
const OutcomeChangesRequested = "changes_requested"

// ReviewFeedbackLimit bounds accepted review feedback in bytes.
const ReviewFeedbackLimit = 16 * 1024
const acceptedDirectory = "accepted-reviews"
