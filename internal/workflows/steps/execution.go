package steps

import (
	"time"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

// ExecutionRequest supplies only the resolved data a concrete step needs to
// schedule work. It has no graph, catalog, database or concrete activity type.
type ExecutionRequest struct {
	Invocation               Invocation
	Input                    any
	Queue, WorkspaceGroup    string
	WorkspaceName            string
	LocalWorkspaces          []string
	Conversation             string
	ActivityID               string
	Timeout, ScheduleTimeout time.Duration
	Attempts                 int
	Runtime                  *agentconfig.Runtime
}
