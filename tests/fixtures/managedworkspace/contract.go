// Package managedworkspace supplies the native activity used by the isolated
// workspace-management proof. It is not a production worker protocol.
package managedworkspace

import (
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	EnvModelKey    = "WORKSPACE_PROOF_MODEL_KEY"
	WorkerID       = "development"
	WorkerRevision = "1"
	ActivityName   = "ManagedWorkspaceProofV1"
	RuntimeFile    = ".workspace-proof.json"
	ContentFile    = "content.txt"
	AttemptFile    = "attempts.txt"
	Group          = "development"
	Name           = "working"
	SharedQueue    = "workspace-proof-session"
	QueueA         = "workspace-proof-a"
	QueueB         = "workspace-proof-b"
	EndpointA      = "workspace-transfer-a"
	EndpointB      = "workspace-transfer-b"
	SSHPort        = "2222"
	SSHClientKey   = "/workspace-ssh-client/id_ed25519"
	SSHKnownHosts  = "/workspace-ssh-client/known_hosts"
	EnvQueue       = "WORKSPACE_PROOF_QUEUE"
	EnvIdentity    = "WORKSPACE_PROOF_ID"
	EnvEnabled     = "WORKSPACE_PROOF_ENABLED"
	EnvTemporal    = "TEMPORAL_ADDRESS"
	EnvNamespace   = "TEMPORAL_NAMESPACE"
	EnvEndpoint    = "WORKSPACE_PROOF_ENDPOINT"
)

type Runtime struct {
	Target workspaceflow.Target `json:"target"`
}

type Input struct {
	steps.Invocation
	Runtime      *agentconfig.Runtime `json:"runtime,omitempty"`
	Workspace    workspace.ID         `json:"workspace"`
	Expected     string               `json:"expected,omitempty"`
	Value        string               `json:"value"`
	FailAttempts int                  `json:"fail_attempts,omitempty"`
	Wait         bool                 `json:"wait,omitempty"`
}

type Output struct {
	NativeID string `json:"native_id,omitempty"`
	Outcome  string `json:"outcome"`
	Host     string `json:"host"`
	Attempt  int    `json:"attempt"`
}
