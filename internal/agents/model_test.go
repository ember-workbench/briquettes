package agents

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestTemplateReferences(t *testing.T) {
	for _, tc := range []struct {
		name     string
		template AgentTemplate
		valid    bool
	}{
		{"empty declarations", AgentTemplate{}, true},
		{"named model", AgentTemplate{Model: &ModelReference{Namespace: "team", Name: "fast"}}, true},
		{"model without namespace", AgentTemplate{Model: &ModelReference{Name: "fast"}}, false},
		{"model without name", AgentTemplate{Model: &ModelReference{Namespace: "team"}}, false},
		{"direct prompt", AgentTemplate{SystemPrompt: "hello"}, true},
		{"library prompt", AgentTemplate{PromptFrom: &PromptReference{Library: "lib", Key: "key"}}, true},
		{"two prompt sources", AgentTemplate{SystemPrompt: "hello", PromptFrom: &PromptReference{Library: "lib", Key: "key"}}, false},
		{"missing prompt key", AgentTemplate{PromptFrom: &PromptReference{Library: "lib"}}, false},
		{"missing prompt library", AgentTemplate{PromptFrom: &PromptReference{Key: "key"}}, false},
		{"named server", AgentTemplate{MCP: []MCPBinding{{Namespace: "team", Name: "tools", GroupKind: "Service"}}}, true},
		{"missing server namespace", AgentTemplate{MCP: []MCPBinding{{Name: "tools", GroupKind: "Service"}}}, false},
		{"missing server name", AgentTemplate{MCP: []MCPBinding{{Namespace: "team", GroupKind: "Service"}}}, false},
		{"missing server kind", AgentTemplate{MCP: []MCPBinding{{Namespace: "team", Name: "tools"}}}, false},
		{"subagent", AgentTemplate{Subagents: []Subagent{{Alias: "child", Template: "other", Mode: "Handoff"}}}, true},
		{"missing alias", AgentTemplate{Subagents: []Subagent{{Template: "other", Mode: "Handoff"}}}, false},
		{"missing target", AgentTemplate{Subagents: []Subagent{{Alias: "child", Mode: "Handoff"}}}, false},
		{"missing mode", AgentTemplate{Subagents: []Subagent{{Alias: "child", Template: "other"}}}, false},
		{"named include", AgentTemplate{PromptSources: []PromptSource{{Name: "lib"}}}, true},
		{"unnamed include", AgentTemplate{PromptSources: []PromptSource{{Alias: "shared"}}}, false},
		{"duplicate include", AgentTemplate{PromptSources: []PromptSource{{Name: "lib"}, {Name: "lib", Alias: "second"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.template.ID = uuid.New()
			require.Equal(t, tc.valid, tc.template.valid())
		})
	}
}
