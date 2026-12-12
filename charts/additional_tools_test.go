package charts

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func templateMCPBindings(t *testing.T, resources []resource, name string) map[string]map[string]any {
	t.Helper()
	result := map[string]map[string]any{}
	tools, _ := find(t, resources, "AgentTemplate", name).Spec["tools"].([]any)
	for _, tool := range tools {
		binding := tool.(map[string]any)
		if mcp, ok := binding["mcp"].(map[string]any); ok {
			key := mcp["server"].(map[string]any)["name"].(string)
			require.NotContains(t, result, key, "server bindings must be consolidated")
			result[key] = mcp
		}
	}
	return result
}

func TestChartTemplateToolAdditionsPreserveDefaults(t *testing.T) {
	baseline := render(t, "trial", "other")
	resources := renderOverrides(t, `
mcpServers:
  docs:
    existingRef: {name: documentation}
    egressPolicyRefs: [{name: docs}]
  logs:
    existingRef: {name: logs}
    egressPolicyRefs: [{name: logs}]
egressPolicies:
  docs:
    existingRef: {name: docs-auth}
  logs:
    existingRef: {name: logs-auth}
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: docs}
          tools: [resolve-library-id, query-docs]
  platform:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: logs}
          tools: [search_logs]
`)
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		t.Run(role, func(t *testing.T) {
			name := "trial-" + role
			before := templateMCPBindings(t, baseline, name)
			after := templateMCPBindings(t, resources, name)
			if role == "review" {
				require.Equal(t, []any{"resolve-library-id", "query-docs"}, after["documentation"]["tools"])
				delete(after, "documentation")
			}
			if role == "platform" {
				require.Equal(t, []any{"search_logs"}, after["logs"]["tools"])
				delete(after, "logs")
			}
			require.Equal(t, before, after, "inherited role permissions must survive additions")
			policies := find(t, resources, "Agent", name).Spec["egressPolicyRefs"]
			if role == "review" {
				require.Contains(t, policies, map[string]any{"name": "docs-auth"})
			} else {
				require.NotContains(t, policies, map[string]any{"name": "docs-auth"})
			}
			if role == "platform" {
				require.Contains(t, policies, map[string]any{"name": "logs-auth"})
			} else {
				require.NotContains(t, policies, map[string]any{"name": "logs-auth"})
			}
		})
	}
	validateTemplateSchemas(t, resources)
}

func TestChartDuplicateMCPAdditionsMergeByResolvedIdentity(t *testing.T) {
	resources := renderOverrides(t, `
mcpServers:
  first:
    existingRef: {name: shared-docs}
    egressPolicyRefs: [{name: first}]
  second:
    existingRef: {name: shared-docs, namespace: other}
    egressPolicyRefs: [{name: second}]
egressPolicies:
  first: {existingRef: {name: first-auth}}
  second: {existingRef: {name: second-auth}}
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: first}
          tools: [read, search, read]
      - mcp:
          server: {kind: RemoteMCPServer, name: second}
          requireApproval: false
          tools: [search, explain]
`)
	binding := templateMCPBindings(t, resources, "trial-review")["shared-docs"]
	require.Equal(t, []any{"read", "search", "explain"}, binding["tools"])
	require.ElementsMatch(t, []any{map[string]any{"name": "first-auth"}, map[string]any{"name": "second-auth"}}, find(t, resources, "Agent", "trial-review").Spec["egressPolicyRefs"])
	require.NotContains(t, templateMCPBindings(t, resources, "trial-spec"), "shared-docs", "additions must not change another template's permissions")
}

func TestChartToolReplacementStillReceivesAdditions(t *testing.T) {
	resources := renderOverrides(t, `
agentTemplates:
  review:
    spec:
      tools:
        - mcp:
            server: {kind: RemoteMCPServer, name: briquettes}
            tools: [br_get_sandbox]
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: briquettes}
          tools: [br_sandbox_read_file]
`)
	require.Equal(t, []any{"br_get_sandbox", "br_sandbox_read_file"}, templateMCPBindings(t, resources, "trial-review")["trial-briquettes"]["tools"])
	require.NotContains(t, find(t, resources, "Agent", "trial-review").Spec, "egressPolicyRefs")
}

func TestChartParentToolAdditionsDoNotApplyToChildTemplates(t *testing.T) {
	resources := renderOverrides(t, `
mcpServers:
  docs:
    existingRef: {name: docs}
    egressPolicyRefs: [{name: docs}]
egressPolicies:
  docs: {existingRef: {name: docs-auth}}
agentTemplates:
  external:
    existingRef: {name: external-template}
  child:
    spec:
      modelConfig: {name: coding}
  platform:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: docs}
          tools: [read]
      - subAgent:
          name: child
          description: Documentation investigator
          templateRef: {name: child}
agents:
  review:
    template: {ref: {name: external}}
`)
	require.Empty(t, templateMCPBindings(t, resources, "trial-child"), "children must not inherit parent tools")
	require.Empty(t, find(t, resources, "AgentTemplate", "trial-child").Spec["tools"], "children must not inherit the parent's subagent binding")
	require.Equal(t, []any{"read"}, templateMCPBindings(t, resources, "trial-platform")["docs"]["tools"])
	require.Contains(t, find(t, resources, "Agent", "trial-platform").Spec["egressPolicyRefs"], map[string]any{"name": "docs-auth"})
	require.Equal(t, map[string]any{"ref": map[string]any{"name": "external-template"}}, find(t, resources, "Agent", "trial-review").Spec["template"])
	for _, r := range resources {
		if r.Kind == "AgentTemplate" {
			require.NotEqual(t, "trial-external", r.Metadata.Name)
		}
	}
	require.NotContains(t, find(t, resources, "Agent", "trial-review").Spec, "egressPolicyRefs", "external templates must not acquire additions or their policies")
	validateTemplateSchemas(t, resources)
}

func TestChartAllToolsBindingsRemainExplicit(t *testing.T) {
	resources := renderOverrides(t, `
mcpServers:
  docs: {existingRef: {name: docs}}
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: docs}
`)
	require.NotContains(t, templateMCPBindings(t, resources, "trial-review")["docs"], "tools")
}

func validateTemplateSchemas(t *testing.T, resources []resource) {
	t.Helper()
	body, err := os.ReadFile("testdata/agenttemplates-kagent-558e3d761d8e.schema.json")
	require.NoError(t, err)
	var document any
	require.NoError(t, json.Unmarshal(body, &document))
	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource("schema.json", document))
	schema, err := compiler.Compile("schema.json")
	require.NoError(t, err)
	for _, resource := range resources {
		if resource.Kind != "AgentTemplate" {
			continue
		}
		data, err := json.Marshal(map[string]any{"spec": resource.Spec})
		require.NoError(t, err)
		var value any
		require.NoError(t, json.Unmarshal(data, &value))
		require.NoError(t, schema.Validate(value), "rendered template %s", resource.Metadata.Name)
	}
}

func TestChartRejectsConflictingToolAdditions(t *testing.T) {
	binary := os.Getenv("HELM_BIN")
	if binary == "" {
		t.Skip("set HELM_BIN")
	}
	for _, tc := range []struct{ name, values, want string }{
		{"approval conflict", `{"agentTemplates":{"review":{"additionalTools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"briquettes"},"requireApproval":true,"tools":["br_get_sandbox"]}}]}}}`, "conflicting MCP binding options"},
		{"all tools cannot widen list", `{"agentTemplates":{"review":{"additionalTools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"briquettes"}}}]}}}`, "cannot combine all-tools access"},
		{"empty addition", `{"agentTemplates":{"review":{"additionalTools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"briquettes"},"tools":[]}}]}}}`, "must not be empty"},
		{"unknown server", `{"agentTemplates":{"review":{"additionalTools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"missing"},"tools":["read"]}}]}}}`, "unknown mcpServers reference"},
		{"removed global additions", `{"agentTemplateDefaults":{"additionalTools":[]}}`, "agentTemplateDefaults"},
		{"external template local additions", `{"agentTemplates":{"external":{"existingRef":{"name":"outside"},"additionalTools":[]}}}`, "oneOf"},
		{"conflicting subagent additions", `{"agentTemplates":{"platform":{"spec":{"tools":[{"subAgent":{"name":"helper","description":"Original","templateRef":{"name":"review"}}}]},"additionalTools":[{"subAgent":{"name":"helper","description":"Changed","templateRef":{"name":"spec"}}}]}}}`, "conflicting subagent binding"},
		{"two tool types", `{"agentTemplates":{"review":{"additionalTools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"briquettes"}},"subAgent":{"name":"child","description":"child","templateRef":{"name":"spec"}}}]}}}`, "oneOf"},
	} {
		t.Run(tc.name, func(t *testing.T) { rejectTools(t, binary, tc.values, tc.want) })
	}
}

func rejectTools(t *testing.T, binary, values, want string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "values.json")
	require.NoError(t, os.WriteFile(path, []byte(values), 0o600))
	out, err := exec.CommandContext(t.Context(), binary, "template", "trial", "briquettes", "-f", "testdata/direct.yaml", "-f", path).CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), want)
}

func TestChartCombinedToolLimits(t *testing.T) {
	binary := os.Getenv("HELM_BIN")
	if binary == "" {
		t.Skip("set HELM_BIN")
	}
	var tools []string
	for i := 0; i < 45; i++ {
		tools = append(tools, fmt.Sprintf("extra_%d", i))
	}
	binding := map[string]any{"mcp": map[string]any{"server": map[string]any{"kind": "RemoteMCPServer", "name": "briquettes"}, "tools": tools}}
	values, err := json.Marshal(map[string]any{"agentTemplates": map[string]any{"review": map[string]any{"additionalTools": []any{binding}}}})
	require.NoError(t, err)
	rejectTools(t, binary, string(values), "combined MCP tools exceed")
	var additions []any
	servers := map[string]any{}
	for i := 0; i < 49; i++ {
		name := fmt.Sprintf("extra-%d", i)
		servers[name] = map[string]any{"existingRef": map[string]any{"name": name}}
		b := map[string]any{"mcp": map[string]any{"server": map[string]any{"kind": "RemoteMCPServer", "name": name}, "tools": []string{"read"}}}
		additions = append(additions, b)
	}
	values, err = json.Marshal(map[string]any{"mcpServers": servers, "agentTemplates": map[string]any{"platform": map[string]any{"additionalTools": additions}}})
	require.NoError(t, err)
	rejectTools(t, binary, string(values), "combined tool bindings exceed")
}

func TestChartEmptyBaseStillReceivesTemplateAdditions(t *testing.T) {
	resources := renderOverrides(t, `
agentTemplates:
  foreman:
    spec: {tools: []}
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: briquettes}
          tools: [br_get_sandbox]
`)
	bindings := templateMCPBindings(t, resources, "trial-foreman")
	require.Len(t, bindings, 1)
	require.Equal(t, []any{"br_get_sandbox"}, bindings["trial-briquettes"]["tools"])
	require.NotContains(t, find(t, resources, "Agent", "trial-foreman").Spec, "egressPolicyRefs", "cleared GitHub bindings must not retain credentials")
}

func TestChartSameMCPNameInDifferentNamespacesDoesNotMerge(t *testing.T) {
	resources := renderOverrides(t, `
mcpServers:
  first: {existingRef: {name: docs, namespace: first}}
  second: {existingRef: {name: docs, namespace: second}}
agentTemplates:
  review:
    additionalTools:
      - mcp:
          server: {kind: RemoteMCPServer, name: first}
          tools: [read_first]
      - mcp:
          server: {kind: RemoteMCPServer, name: second}
          tools: [read_second]
`)
	var namespaces []string
	for _, tool := range find(t, resources, "AgentTemplate", "trial-review").Spec["tools"].([]any) {
		mcp := tool.(map[string]any)["mcp"].(map[string]any)
		server := mcp["server"].(map[string]any)
		if server["name"] == "docs" {
			namespaces = append(namespaces, server["namespace"].(string))
		}
	}
	require.Equal(t, []string{"first", "second"}, namespaces)
}
