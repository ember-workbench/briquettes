// Package coordination owns durable work-item coordination and private execution mappings.
package coordination

import (
	"context"
	"log/slog"
	"sort"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
)

// Remote is the narrow agent I/O boundary used by coordination activities.
// Implementations must honor cancellation and must not silently retry uncertain sends.
type Remote interface {
	// Card discovers the named agent and returns its public selection information.
	Card(context.Context, string, config.AgentRef) (kagent.AgentOption, error)
	// Send accepts one invocation without waiting for its eventual result.
	Send(context.Context, kagent.SendRequest) (kagent.TaskRef, error)
	// Task reads the authoritative state of a previously accepted invocation.
	Task(context.Context, kagent.TaskRequest) (kagent.TaskSnapshot, error)
}

const foremanAgentName = "foreman"

// Activities performs remote I/O outside deterministic workflow execution.
// Temporal records successful activity results so workflow replay reuses them.
type Activities struct{ Remote Remote }

// Prepare validates discovery of the foreman and configured delegates.
// It returns delegate options sorted by logical name for stable initial input.
func (a *Activities) Prepare(ctx context.Context, input Input) ([]kagent.AgentOption, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, input.Item.ID))
	if _, err := a.Remote.Card(ctx, foremanAgentName, input.Foreman); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(input.Agents))
	for name := range input.Agents {
		names = append(names, name)
	}
	sort.Strings(names)
	options := make([]kagent.AgentOption, 0, len(names))
	for _, name := range names {
		option, err := a.Remote.Card(ctx, name, input.Agents[name])
		if err != nil {
			return nil, err
		}
		options = append(options, option)
	}
	return options, nil
}

// Send adds application correlation and dispatches an invocation through Remote.
// A successful activity result durably records its provider reference.
func (a *Activities) Send(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String(logging.InvocationID, r.InvocationID))
	return a.Remote.Send(ctx, r)
}

// Task adds application correlation and fetches a previously accepted invocation.
// Its result is recorded before the workflow validates and applies the answer.
func (a *Activities) Task(ctx context.Context, r kagent.TaskRequest) (kagent.TaskSnapshot, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String(logging.InvocationID, r.InvocationID))
	return a.Remote.Task(ctx, r)
}
