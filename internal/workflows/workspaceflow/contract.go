// Package workspaceflow sequences workspace-manager activities around existing
// Temporal business activities. It performs no file or process I/O.
package workspaceflow

import (
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	WorkerUnavailableErrorType = "WorkspaceWorkerUnavailable"
	InvalidWorkspaceErrorType  = "InvalidExecutionWorkspace"
	ManagerQueue               = "workspace-manager"
	DescribeActivity           = "DescribeWorkspaceWorkerV1"
	SetupActivity              = "SetupExecutionWorkspaceV1"
	SaveActivity               = "SaveExecutionWorkspaceV1"
	CleanupActivity            = "CleanupExecutionWorkspaceV1"
)

// CopyRef addresses a saved execution/group copy independently of a worker.
type CopyRef struct {
	ExecutionID string `json:"execution_id"`
	Group       string `json:"group"`
	RunID       string `json:"run_id"`
	StepID      string `json:"step_id"`
	Visit       int    `json:"visit"`
}

// Target identifies the physical worker selected by workspace setup.
type Target = workspace.Target

type SetupInput struct {
	Target     Target           `json:"target"`
	Invocation steps.Invocation `json:"invocation"`
	Group      string           `json:"group"`
	Names      []string         `json:"names"`
	Source     *CopyRef         `json:"source,omitempty"`
}

type SaveInput struct {
	Output         steps.Result     `json:"output"`
	BusinessFailed bool             `json:"business_failed"`
	Invocation     steps.Invocation `json:"invocation"`
	Group          string           `json:"group"`
	RunID          string           `json:"run_id"`
	Target         Target           `json:"target"`
}

type CleanupInput struct {
	Target Target  `json:"target"`
	Saved  CopyRef `json:"saved"`
}

// Request keeps management retry options separate from the business callback.
type Request struct {
	Setup          SetupInput
	ActivityID     string
	ManagerOptions workflow.ActivityOptions
	WorkerQueue    string
	SessionOptions workflow.SessionOptions
}

type Result struct {
	businessErr error
	Output      steps.Result `json:"output"`
	Saved       CopyRef      `json:"saved"`
}

// DescribeInput is run inside the short-lived business-worker session.
type DescribeInput struct{ steps.Invocation }
