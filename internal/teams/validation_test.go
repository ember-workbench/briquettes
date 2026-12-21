package teams

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
)

func TestConfiguredCapabilities(t *testing.T) {
	foreman := agents.Profile{
		ConfigurationAvailable: true,
		Summary:                agents.Summary{Name: "lead"},
		ToolServers: []agents.ToolServer{{
			Name: "custom-server", Available: true, AllTools: true,
			Tools: []agents.Tool{
				{Name: "br_get_work_item"}, {Name: "br_complete_work_item"},
				{Name: "br_list_experts"}, {Name: "br_send_expert_message"},
				{Name: "br_get_expert_response"}, {Name: "br_request_sandbox"},
				{Name: "br_sandbox_write_file"},
			},
		}},
	}
	require.Empty(t, Validate([]agents.Profile{foreman}))
	expert := agents.Profile{ConfigurationAvailable: true, Summary: agents.Summary{Name: "expert", Archived: true}}
	feedback := Validate([]agents.Profile{foreman, expert})
	require.Len(t, feedback, 1)
	require.True(t, feedback[0].Error)

	foreman.ToolServers[0].AllTools = false
	foreman.ToolServers[0].Tools = []agents.Tool{{Name: "br_get_work_item"}, {Name: "br_complete_work_item"}}
	feedback = Validate([]agents.Profile{foreman})
	require.Len(t, feedback, 2)
	for _, f := range feedback {
		require.False(t, f.Error)
	}
	feedback = Validate([]agents.Profile{foreman, {Summary: agents.Summary{Name: "unknown"}}})
	require.True(t, feedback[0].Error)
}

func TestUnresolvedAllToolsBindingPermitsWorkWithWarnings(t *testing.T) {
	foreman := agents.Profile{
		ConfigurationAvailable: true,
		Summary:                agents.Summary{Name: "lead"},
		ToolServers:            []agents.ToolServer{{Name: "unresolved-server", AllTools: true}},
	}
	feedback := Validate([]agents.Profile{foreman})
	require.NotEmpty(t, feedback)
	for _, f := range feedback {
		require.False(t, f.Error)
	}
	foreman.ToolServers[0].Available = true
	feedback = Validate([]agents.Profile{foreman})
	require.True(t, feedback[0].Error)
}
