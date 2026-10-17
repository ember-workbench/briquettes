package contracts

// These names are the wire contract between independently running services.
// Keep them stable: Temporal records workflow and activity names in history.
const (
	WorkflowName      = "Workflow"
	OrchestratorQueue = "factory-orchestrator"
	CoderQueue        = "factory-coder"
	ReviewerQueue     = "factory-reviewer"
	CoderActivity     = "Code"
	ReviewerActivity  = "ReviewCandidate"
	StatusQuery       = "status"
)

const (
	PrepareWorkspaceActivity = "PrepareWorkspaceV1"
	CommitCheckpointActivity = "CommitCheckpointV1"
	PushCandidateActivity    = "PushCandidateV1"
	ExportPatchActivity      = "ExportPatchV1"
	InspectGitHubCIActivity  = "InspectGitHubCIV1"
	ImplementActivity        = "ImplementV1"
	AgentReviewActivity      = "ReviewV1"
	ReportActivity           = "ReportV1"
)
