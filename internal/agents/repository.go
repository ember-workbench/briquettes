package agents

import "context"

// Repository archives superseded identities and saves the current occupant
// in the caller's transaction. A nil occupant means confirmed absence.
type Repository interface {
	SaveDiscovery(context.Context, string, []MCPServer) error
	SaveAgent(context.Context, string, string, *Agent) error
	SavePolicy(context.Context, string, string, *EgressPolicy) error
	SaveLibrary(context.Context, string, string, *PromptLibrary) error
	SaveModel(context.Context, string, string, *ModelConfig) error
	SaveTemplate(context.Context, string, string, *AgentTemplate) error
	SaveHarness(context.Context, string, string, *Harness) error
	SaveSandboxTemplate(context.Context, string, string, *SandboxTemplate) error
}

// Transactions scopes a change and its affected links.
type Transactions interface {
	Begin(context.Context) (context.Context, error)
	Commit(context.Context) error
	Rollback(context.Context)
}
