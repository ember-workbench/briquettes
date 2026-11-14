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

// Remote is the only remote-agent boundary substituted in workflow tests.
type Remote interface {
	Card(context.Context, string, config.AgentRef) (kagent.AgentOption, error)
	Send(context.Context, kagent.SendRequest) (kagent.TaskRef, error)
	Task(context.Context, kagent.TaskRequest) (kagent.TaskSnapshot, error)
}

const foremanAgentName = "foreman"

type Activities struct{ Remote Remote }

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
func (a *Activities) Send(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String(logging.InvocationID, r.InvocationID))
	return a.Remote.Send(ctx, r)
}
func (a *Activities) Task(ctx context.Context, r kagent.TaskRequest) (kagent.TaskSnapshot, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String(logging.InvocationID, r.InvocationID))
	return a.Remote.Task(ctx, r)
}
