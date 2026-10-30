package executions

import (
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

// RequestContext supplies validated job context to explicit step bindings.
type RequestContext struct {
	Workflow string `json:"workflow"`
}

// WorkflowSource identifies the immutable configuration read at submission.
type WorkflowSource struct {
	Kind         string `json:"kind,omitempty"`
	ConfigDigest string `json:"config_digest,omitempty"`
	Path         string `json:"path"`
}

// Snapshot is the frozen start input recorded in Temporal events. Its digest
// covers the definition, inputs, request context, source, and selected workers.
// Workers receive explicit operation inputs derived from this snapshot.
type Snapshot struct {
	AgentSettings map[string]*agentconfig.Runtime        `json:"agent_settings,omitempty"`
	RepositoryID  string                                 `json:"repository_id,omitempty"`
	Request       RequestContext                         `json:"request"`
	Source        WorkflowSource                         `json:"source"`
	ExecutionID   string                                 `json:"execution_id"`
	Definition    definition.Definition                  `json:"definition"`
	Inputs        map[string]string                      `json:"inputs"`
	Workers       map[string]definition.WorkerDescriptor `json:"workers"`
	Digest        string                                 `json:"digest"`
}
