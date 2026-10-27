package definition

import "github.com/ember-workbench/briquettes/internal/agentconfig"

// RequestContext supplies validated job context to explicit step bindings.
type RequestContext struct {
	Workflow string `json:"workflow"`
}

// WorkflowSource identifies the immutable configuration read at submission.
type WorkflowSource struct {
	Kind         string `json:"kind,omitempty"`
	ConfigDigest string `json:"config_digest,omitempty"`
	Repository   string `json:"repository"`
	BaseBranch   string `json:"base_branch"`
	Commit       string `json:"commit"`
	Path         string `json:"path"`
}

// Execution is the frozen start input recorded in Temporal history. Its digest
// covers the definition, inputs, request context, source, and selected workers.
// Workers receive explicit operation inputs derived from this snapshot.
type Execution struct {
	AgentSettings map[string]*agentconfig.Runtime `json:"agent_settings,omitempty"`
	RepositoryID  string                          `json:"repository_id,omitempty"`
	Request       RequestContext                  `json:"request"`
	Source        WorkflowSource                  `json:"source"`
	RunID         string                          `json:"run_id"`
	Definition    Definition                      `json:"definition"`
	Inputs        map[string]string               `json:"inputs"`
	Workers       map[string]WorkerDescriptor     `json:"workers"`
	Digest        string                          `json:"digest"`
}
