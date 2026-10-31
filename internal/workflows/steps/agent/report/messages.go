package report

import (
	"context"
	"io"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// AgentContext contains the work description and resolved settings used to build this step's prompt.
type AgentContext struct {
	Runtime         *agentconfig.Runtime `json:"agent_runtime,omitempty"`
	Instructions    string               `json:"instructions,omitempty"`
	TaskTitle       string               `json:"task_title"`
	TaskDescription string               `json:"task_description,omitempty"`
	IssueURL        string               `json:"issue_url,omitempty"`
	Feedback        string               `json:"feedback,omitempty"`
}

// Input carries typed report publication inputs, invocation identity and the caller's workspace reference.
type Input struct {
	Workspace    workspace.ID `json:"workspace"`
	Conversation string       `json:"conversation,omitempty"`
	steps.Invocation
	AgentContext
}

// Result contains the published report reference and the accepted summary.
type Result struct {
	Workspace workspace.ID `json:"workspace"`
	Outcome   string       `json:"outcome"`
	Summary   string       `json:"summary"`
	Report    artifact.Ref `json:"report"`
}

// ReceiptStore loads and saves results under the exact invocation and input digest.
type ReceiptStore interface {
	LoadReceipt(context.Context, steps.Invocation, string, any) (bool, error)
	SaveReceipt(context.Context, steps.Invocation, string, any) error
}

// ContentPublisher stores immutable report bytes and returns a retrievable artifact reference.
type ContentPublisher interface {
	Put(context.Context, string, string, io.Reader) (artifact.Ref, error)
}

// Activities owns report publication activity dependencies and workspace/receipt handling.
type Activities struct {
	Agent      *agentinvocation.Briquettes
	Workspaces *workspace.Manager
	Receipts   ReceiptStore
	Publisher  ContentPublisher
}

// ActivityName is the Temporal wire name for this step's agent activity.
const ActivityName = "ReportV1"

// OutcomeCompleted identifies a successful completion outcome.
const OutcomeCompleted = "completed"
const acceptedDirectory = "accepted-reports"
