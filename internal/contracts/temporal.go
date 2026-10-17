package contracts

// These names are the wire contract between independently running services.
// Keep them stable: Temporal records workflow and activity names in history.
const (
	WorkflowName      = "FactoryWorkflowV1"
	OrchestratorQueue = "factory-orchestrator"
	StatusQuery       = "status"
)

const (
	PrepareWorkspaceActivity      = "PrepareWorkspaceV1"
	CommitWorkspaceActivity       = "CommitWorkspaceV1"
	PushCandidateActivity         = "PushCandidateV1"
	ExportPatchActivity           = "ExportPatchV1"
	InspectGitHubCIActivity       = "InspectGitHubCIV1"
	InspectGitHubCommitCIActivity = "InspectGitHubCIV2"
	CreateGitHubPRActivity        = "CreateGitHubPRV1"
	ImplementActivity             = "ImplementV1"
	AgentReviewActivity           = "ReviewV1"
	ReportActivity                = "ReportV1"
)
