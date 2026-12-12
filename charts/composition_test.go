package charts

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// renderOverrides exercises Helm's actual multi-file merge, including null removal.
func renderOverrides(t *testing.T, values string) []resource {
	t.Helper()
	path := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(path, []byte(values), 0o600))
	return render(t, "trial", "other", "-f", path)
}

func TestChartRoleIndependentRuntimeAndModel(t *testing.T) {
	resources := renderOverrides(t, `
harnesses:
  plain:
    spec:
      kagent: {}
agentTemplates:
  platform:
    spec:
      modelConfig: {name: coding}
  spec:
    spec:
      modelConfig: {name: glm-5-3-flash}
agents:
  platform:
    harnessRef: {name: codex}
  spec:
    harnessRef: {name: plain}
`)
	require.Equal(t, map[string]any{"name": "trial-codex"}, find(t, resources, "Agent", "trial-platform").Spec["harnessRef"])
	require.Equal(t, map[string]any{"name": "trial-coding"}, find(t, resources, "AgentTemplate", "trial-platform").Spec["modelConfig"])
	require.Equal(t, map[string]any{"name": "trial-plain"}, find(t, resources, "Agent", "trial-spec").Spec["harnessRef"])
	require.Contains(t, find(t, resources, "Harness", "trial-plain").Spec, "kagent")
	require.NotContains(t, find(t, resources, "Harness", "trial-plain").Spec["kagent"], "compaction")
	require.Contains(t, find(t, resources, "Agent", "trial-spec").Spec["egressPolicyRefs"], map[string]any{"name": "trial-ollama"})
}

func TestChartCustomMCPAndSharedTemplate(t *testing.T) {
	resources := renderOverrides(t, `
harnesses:
  investigation:
    spec:
      kagent: {}
mcpServers:
  tickets:
    labels: {kagent.dev/discovery: disabled}
    annotations: {example.com/owner: operations}
    spec:
      description: Issue investigation
      url: https://tickets.example/mcp
      protocol: SSE
      timeout: 45s
      headersFrom:
        - name: X-API-Key
          valueFrom: {type: Secret, name: ticket-credentials, key: api-key}
agentTemplates:
  investigation:
    promptFile: review
    spec:
      modelConfig: {name: coding}
      tools:
        - mcp:
            server: {kind: RemoteMCPServer, name: tickets}
            tools: [get_issue, search_issues]
agents:
  spec:
    harnessRef: {name: investigation}
    template: {ref: {name: investigation}}
  review:
    harnessRef: {name: investigation}
    template: {ref: {name: investigation}}
`)
	server := find(t, resources, "RemoteMCPServer", "trial-tickets")
	require.Equal(t, "disabled", server.Metadata.Labels["kagent.dev/discovery"])
	require.Equal(t, "operations", server.Metadata.Annotations["example.com/owner"])
	require.Equal(t, "SSE", server.Spec["protocol"])
	require.Equal(t, "45s", server.Spec["timeout"])
	require.Equal(t, []any{map[string]any{"name": "X-API-Key", "valueFrom": map[string]any{"type": "Secret", "name": "ticket-credentials", "key": "api-key"}}}, server.Spec["headersFrom"])
	template := find(t, resources, "AgentTemplate", "trial-investigation")
	require.Equal(t, []any{map[string]any{"mcp": map[string]any{"server": map[string]any{"kind": "RemoteMCPServer", "name": "trial-tickets"}, "tools": []any{"get_issue", "search_issues"}}}}, template.Spec["tools"])
	require.Contains(t, find(t, resources, "Harness", "trial-investigation").Spec, "kagent")
	for _, role := range []string{"spec", "review"} {
		require.Equal(t, map[string]any{"name": "trial-investigation"}, find(t, resources, "Agent", "trial-"+role).Spec["harnessRef"])
		require.Equal(t, map[string]any{"ref": map[string]any{"name": "trial-investigation"}}, find(t, resources, "Agent", "trial-"+role).Spec["template"])
	}
	require.NotContains(t, find(t, resources, "Agent", "trial-spec").Spec, "egressPolicyRefs", "unused GitHub tools must not grant GitHub credentials")
	require.Contains(t, find(t, resources, "Agent", "trial-implement").Spec["egressPolicyRefs"], map[string]any{"name": "trial-github"})
	count := 0
	for _, r := range resources {
		if r.Kind == "AgentTemplate" && r.Metadata.Name == "trial-investigation" {
			count++
		}
	}
	require.Equal(t, 1, count)
}

func TestChartExistingResources(t *testing.T) {
	resources := renderOverrides(t, `
harnesses:
  external:
    existingRef: {name: platform-runtime}
models:
  external:
    existingRef: {name: shared-model, namespace: shared}
    egressPolicyRefs: [{name: credentials}]
mcpServers:
  external:
    existingRef: {name: shared-tools, namespace: shared}
    egressPolicyRefs: [{name: credentials}]
egressPolicies:
  credentials:
    existingRef: {name: shared-auth}
agentTemplates:
  external:
    existingRef: {name: platform-behavior}
  local:
    spec:
      modelConfig: {name: external}
      tools:
        - mcp:
            server: {kind: RemoteMCPServer, name: external}
            tools: [read_status]
agents:
  platform:
    harnessRef: {name: external}
    template: {ref: {name: external}}
  review:
    template: {ref: {name: local}}
`)
	require.Equal(t, map[string]any{"name": "platform-runtime"}, find(t, resources, "Agent", "trial-platform").Spec["harnessRef"])
	require.Equal(t, map[string]any{"ref": map[string]any{"name": "platform-behavior"}}, find(t, resources, "Agent", "trial-platform").Spec["template"])
	template := find(t, resources, "AgentTemplate", "trial-local")
	require.Equal(t, map[string]any{"name": "shared-model", "namespace": "shared"}, template.Spec["modelConfig"])
	binding := template.Spec["tools"].([]any)[0].(map[string]any)["mcp"].(map[string]any)
	require.Equal(t, map[string]any{"kind": "RemoteMCPServer", "name": "shared-tools", "namespace": "shared"}, binding["server"])
	require.Equal(t, []any{map[string]any{"name": "shared-auth"}}, find(t, resources, "Agent", "trial-review").Spec["egressPolicyRefs"])
	for _, r := range resources {
		require.NotEqual(t, "trial-external", r.Metadata.Name)
		require.NotEqual(t, "trial-credentials", r.Metadata.Name)
	}
}

func TestChartSummarizerPolicyAndCompactionRemoval(t *testing.T) {
	resources := renderOverrides(t, `
models:
  gpt-6-luna:
    egressPolicyRefs: [{name: summary}]
egressPolicies:
  summary:
    existingRef: {name: summary-auth}
harnesses:
  foreman:
    compactionPromptFile: null
    spec:
      kagent:
        compaction: null
`)
	require.Contains(t, find(t, resources, "Harness", "trial-foreman").Spec, "kagent")
	require.NotContains(t, find(t, resources, "Harness", "trial-foreman").Spec["kagent"], "compaction")
	require.ElementsMatch(t, []any{map[string]any{"name": "trial-ollama"}, map[string]any{"name": "summary-auth"}}, find(t, resources, "Agent", "trial-platform").Spec["egressPolicyRefs"])
}

func TestChartRemovingGitHubMCPPreservesGitAuthentication(t *testing.T) {
	resources := renderOverrides(t, `
mcpServers:
  github: null
egressPolicies:
  github: null
agentTemplates:
  foreman:
    spec: {tools: null}
  spec:
    spec: {tools: null}
  implement:
    spec: {tools: null}
`)
	git := find(t, resources, "EgressPolicy", "trial-git")
	authentication := git.Spec["destinations"].([]any)[0].(map[string]any)["authentication"].(map[string]any)
	require.Equal(t, map[string]any{"name": "github-credentials", "key": "git-authorization"}, authentication["secretKeyRef"])
	for _, r := range resources {
		require.NotEqual(t, "trial-github", r.Metadata.Name)
	}
}

func TestChartRejectsInvalidResourceComposition(t *testing.T) {
	binary := os.Getenv("HELM_BIN")
	if binary == "" {
		t.Skip("set HELM_BIN")
	}
	for _, tc := range []struct{ name, values, want string }{
		{"missing managed model", `{"agentTemplates":{"spec":{"spec":{"modelConfig":null}}}}`, "agent spec requires a modelConfig for its managed harness"},
		{"Codex Ollama provider", `{"agentTemplates":{"spec":{"spec":{"modelConfig":{"name":"glm-5-3-flash"}}}}}`, "Codex agent spec requires an OpenAI or Bedrock model"},
		{"missing memory model", `{"harnesses":{"foreman":{"spec":{"kagent":{"memory":{"modelConfigRef":{"name":"missing"}}}}}}}`, "unknown models reference missing"},
		{"missing template", `{"agents":{"review":{"template":{"ref":{"name":"missing"}}}}}`, "unknown agentTemplates reference"},
		{"missing MCP", `{"agentTemplates":{"review":{"spec":{"tools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"missing"},"tools":["read"]}}]}}}}`, "unknown mcpServers reference"},
		{"empty tool list", `{"agentTemplates":{"review":{"spec":{"tools":[{"mcp":{"server":{"kind":"RemoteMCPServer","name":"briquettes"},"tools":[]}}]}}}}`, "must not be empty"},
		{"unused dangling policy", `{"models":{"unused":{"spec":{"model":"unused"},"egressPolicyRefs":[{"name":"missing"}]}}}`, "unknown egressPolicies reference"},
		{"reserved policy name", `{"egressPolicies":{"git":{"spec":{"destinations":[{"origin":"https://example.com"}]}}}}`, "chart-owned policy name"},
		{"conflicting Briquettes endpoint", `{"mcpServers":{"briquettes":{"spec":{"url":"https://example.com/mcp"}}}}`, "briquettesEndpoint derives"},
		{"local key namespace", `{"agentTemplates":{"review":{"spec":{"modelConfig":{"name":"coding","namespace":"wrong"}}}}}`, "key references cannot set namespace"},
		{"null runtime", `{"harnesses":{"unused":{"spec":{"kagent":null}}}}`, "oneOf"},

		{"two runtimes", `{"harnesses":{"codex":{"spec":{"kagent":{}}}}}`, "oneOf"},
		{"existing and managed", `{"models":{"coding":{"existingRef":{"name":"shared"}}}}`, "oneOf"},
		{"missing summary", `{"harnesses":{"platform":{"spec":{"kagent":{"compaction":{"summarizer":{"modelConfigRef":{"name":"missing"}}}}}}}}`, "unknown models reference"},
		{"unknown provider", `{"models":{"coding":{"spec":{"provider":"Imaginary"}}}}`, "provider"},
		{"dangling policy", `{"models":{"coding":{"egressPolicyRefs":[{"name":"missing"}]}}}`, "unknown egressPolicies reference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.True(t, json.Valid([]byte(tc.values)))
			path := filepath.Join(t.TempDir(), "values.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.values), 0o600))
			out, err := exec.CommandContext(t.Context(), binary, "template", "trial", "briquettes", "-f", "testdata/direct.yaml", "-f", path).CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), tc.want)
		})
	}
}

func TestChartReplacingDefaultResourcesWithExistingRefs(t *testing.T) {
	resources := renderOverrides(t, `
harnesses:
  codex:
    spec: null
    existingRef: {name: existing-codex}
models:
  coding:
    spec: null
    existingRef: {name: shared-coding, namespace: models}
mcpServers:
  github:
    spec: null
    existingRef: {name: shared-github}
`)
	require.Equal(t, map[string]any{"name": "existing-codex"}, find(t, resources, "Agent", "trial-review").Spec["harnessRef"])
	require.Equal(t, map[string]any{"name": "shared-coding", "namespace": "models"}, find(t, resources, "AgentTemplate", "trial-review").Spec["modelConfig"])
	for _, r := range resources {
		if r.Kind == "Harness" {
			require.NotEqual(t, "trial-codex", r.Metadata.Name)
		}
		if r.Kind == "ModelConfig" {
			require.NotEqual(t, "trial-coding", r.Metadata.Name)
		}
		if r.Kind == "RemoteMCPServer" {
			require.NotEqual(t, "trial-github", r.Metadata.Name)
		}
	}
}

func TestChartSubagentSupplementalPolicies(t *testing.T) {
	resources := renderOverrides(t, `
egressPolicies:
  search:
    existingRef: {name: search-auth}
mcpServers:
  search:
    existingRef: {name: search}
    egressPolicyRefs: [{name: search}]
agentTemplates:
  child:
    spec:
      modelConfig: {name: coding}
      tools:
        - mcp:
            server: {kind: RemoteMCPServer, name: search}
            tools: [search]
  platform:
    spec:
      tools:
        - subAgent:
            name: researcher
            description: Search specialist
            templateRef: {name: child}
`)
	template := find(t, resources, "AgentTemplate", "trial-platform")
	binding := template.Spec["tools"].([]any)[0].(map[string]any)["subAgent"].(map[string]any)
	require.Equal(t, map[string]any{"name": "trial-child"}, binding["templateRef"])
	require.ElementsMatch(t, []any{map[string]any{"name": "trial-ollama"}, map[string]any{"name": "search-auth"}}, find(t, resources, "Agent", "trial-platform").Spec["egressPolicyRefs"])
}

func TestChartAnonymousGitDoesNotSendPlaceholder(t *testing.T) {
	resources := renderOverrides(t, "git:\n  githubCredentials: null\n")
	git := find(t, resources, "EgressPolicy", "trial-git")
	require.Equal(t, []any{map[string]any{"origin": "https://github.com"}}, git.Spec["destinations"])
	sandbox := find(t, resources, "SandboxTemplate", "trial-sandbox")
	for _, entry := range sandbox.Spec["env"].([]any) {
		require.NotEqual(t, "GIT_CONFIG_COUNT", entry.(map[string]any)["name"])
	}
}

func TestChartNullModelOptionCanBeRemovedWhenSwitchingHarness(t *testing.T) {
	resources := renderOverrides(t, `
models:
  coordinator:
    spec:
      openAI:
        reasoningEffort: null
agents:
  foreman:
    harnessRef: {name: codex}
`)
	require.Equal(t, map[string]any{"name": "trial-codex"}, find(t, resources, "Agent", "trial-foreman").Spec["harnessRef"])
	options := find(t, resources, "ModelConfig", "trial-coordinator").Spec["openAI"]
	require.NotContains(t, options, "reasoningEffort")
}
