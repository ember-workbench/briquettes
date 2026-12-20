package charts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChartMemoryModelReferenceAndPolicies(t *testing.T) {
	resources := renderOverrides(t, `
models:
  recall:
    existingRef: {name: recall-model, namespace: memory}
    egressPolicyRefs: [{name: recall}]
egressPolicies:
  recall: {existingRef: {name: recall-auth}}
harnesses:
  foreman:
    spec:
      kagent:
        memory:
          modelConfigRef: {name: recall}
          ttlDays: 7
`)
	memory := find(t, resources, "Harness", "trial-foreman").Spec["kagent"].(map[string]any)["memory"]
	require.Equal(t, map[string]any{"modelConfigRef": map[string]any{"name": "recall-model", "namespace": "memory"}, "ttlDays": 7}, memory)
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		policies, _ := find(t, resources, "Agent", role).Spec["egressPolicyRefs"].([]any)
		if role == "foreman" {
			require.Contains(t, policies, map[string]any{"name": "recall-auth"})
		} else {
			require.NotContains(t, policies, map[string]any{"name": "recall-auth"})
		}
	}
}

func TestChartExternalWorkerPools(t *testing.T) {
	for _, tc := range []struct {
		name         string
		values       string
		wantAgent    map[string]any
		wantSandbox  map[string]any
		managedPools []string
		accounts     []string
	}{
		{
			name: "external agent and sandbox pools",
			values: `
briquettes:
  serviceAccount:
    create: true
workerPools:
  agents:
    existingRef: {name: shared-agents, namespace: shared-workers}
  sandboxes:
    existingRef: {name: shared-sandboxes, namespace: shared-workers}
`,
			wantAgent:   map[string]any{"name": "shared-agents", "namespace": "shared-workers"},
			wantSandbox: map[string]any{"name": "shared-sandboxes", "namespace": "shared-workers"},
			accounts:    []string{"trial"},
		},
		{
			name: "external local agent pool and managed sandbox pool",
			values: `
workerPools:
  agents:
    existingRef: {name: existing-agent-workers}
`,
			wantAgent:    map[string]any{"name": "existing-agent-workers"},
			wantSandbox:  map[string]any{"name": "trial-sandboxes-pool"},
			managedPools: []string{"trial-sandboxes-pool"},
			accounts:     []string{"trial-sandboxes-pool"},
		},
		{
			name: "one external pool for both assignments",
			values: `
workerPools:
  agents: null
  sandboxes: null
  shared:
    existingRef: {name: shared-pool, namespace: shared-workers}
poolAssignments:
  agents: shared
  sandbox: shared
`,
			wantAgent:   map[string]any{"name": "shared-pool", "namespace": "shared-workers"},
			wantSandbox: map[string]any{"name": "shared-pool", "namespace": "shared-workers"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resources := renderOverrides(t, tc.values)
			var pools, accounts []string
			for _, r := range resources {
				switch r.Kind {
				case "WorkerPool":
					pools = append(pools, r.Metadata.Name)
				case "ServiceAccount":
					accounts = append(accounts, r.Metadata.Name)
				}
			}
			require.ElementsMatch(t, tc.managedPools, pools)
			require.ElementsMatch(t, append(tc.accounts, "trial-controller"), accounts)
			for _, name := range []string{"trial-foreman", "trial-platform", "trial-codex"} {
				harness := find(t, resources, "Harness", name)
				require.Equal(t, tc.wantAgent, harness.Spec["substrate"].(map[string]any)["workerPoolRef"])
				require.Equal(t, "other", harness.Metadata.Namespace)
			}
			sandbox := find(t, resources, "SandboxTemplate", "trial-sandbox")
			require.Equal(t, tc.wantSandbox, sandbox.Spec["substrate"].(map[string]any)["workerPoolRef"])
			require.Equal(t, "other", sandbox.Metadata.Namespace)
		})
	}
}

func TestChartExplicitHarnessSubstrate(t *testing.T) {
	resources := renderOverrides(t, `
harnesses:
  codex:
    spec:
      substrate:
        workerPoolRef: {name: gpu-workers, namespace: shared-workers}
        snapshotPolicy: {location: s3://custom/snapshots}
`)
	require.Equal(t, map[string]any{
		"workerPoolRef":  map[string]any{"name": "gpu-workers", "namespace": "shared-workers"},
		"snapshotPolicy": map[string]any{"location": "s3://custom/snapshots"},
	}, find(t, resources, "Harness", "trial-codex").Spec["substrate"])
	require.Equal(t, map[string]any{"name": "trial-agents-pool"}, find(t, resources, "Harness", "trial-foreman").Spec["substrate"].(map[string]any)["workerPoolRef"])
}

func TestChartPromptOverridesSuppressPackagedSources(t *testing.T) {
	for _, tc := range []struct {
		name, values, field string
		want                any
	}{
		{"inline", "agentTemplates:\n  spec:\n    spec:\n      systemPrompt: Custom instructions\n", "systemPrompt", "Custom instructions"},
		{"reference", "agentTemplates:\n  spec:\n    spec:\n      systemPromptFrom: {name: custom-prompts, key: instructions}\n", "systemPromptFrom", map[string]any{"name": "custom-prompts", "key": "instructions"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resources := renderOverrides(t, tc.values)
			template := find(t, resources, "AgentTemplate", "trial-spec")
			require.Equal(t, tc.want, template.Spec[tc.field])
			if tc.field == "systemPrompt" {
				require.NotContains(t, template.Spec, "systemPromptFrom")
			} else {
				require.NotContains(t, template.Spec, "systemPrompt")
			}
			for _, r := range resources {
				if r.Kind == "ConfigMap" {
					require.NotEqual(t, "trial-spec", r.Metadata.Name, "overridden prompt must not generate a packaged ConfigMap")
				}
			}
			require.Equal(t, map[string]any{"name": "trial-review", "key": "system-prompt"}, find(t, resources, "AgentTemplate", "trial-review").Spec["systemPromptFrom"])
			require.NotEmpty(t, find(t, resources, "ConfigMap", "trial-review").Data["system-prompt"])
		})
	}
}

func TestChartGlobalAgentPolicyNamesRemainLiteral(t *testing.T) {
	resources := renderOverrides(t, "egressPolicyRefs:\n  agents: [corp-proxy]\n")
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		policies := find(t, resources, "Agent", role).Spec["egressPolicyRefs"]
		require.Contains(t, policies, map[string]any{"name": "corp-proxy"})
		require.NotContains(t, policies, map[string]any{"name": "trial-corp-proxy"})
	}
}

func TestChartAggregatePolicyLimitAcrossDependencies(t *testing.T) {
	binary := helmBinary
	for _, count := range []int{16, 17} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			policies := map[string]any{}
			var modelRefs, templateRefs []any
			for i := 0; i < count; i++ {
				key := fmt.Sprintf("grant-%d", i)
				policies[key] = map[string]any{"existingRef": map[string]any{"name": key}}
				ref := map[string]any{"name": key}
				if i < 9 {
					modelRefs = append(modelRefs, ref)
				} else {
					templateRefs = append(templateRefs, ref)
				}
			}
			values, err := json.Marshal(map[string]any{
				"egressPolicies": policies,
				"models":         map[string]any{"coding": map[string]any{"egressPolicyRefs": modelRefs}},
				"agentTemplates": map[string]any{"review": map[string]any{"egressPolicyRefs": templateRefs}},
			})
			require.NoError(t, err)
			if count == 17 {
				rejectTools(t, binary, string(values), "combined agent egressPolicyRefs exceed the kagent limit of 16")
				return
			}
			resources := renderOverrides(t, string(values))
			refs := find(t, resources, "Agent", "review").Spec["egressPolicyRefs"]
			require.Len(t, refs, 16)
			for key := range policies {
				require.Contains(t, refs, map[string]any{"name": key})
			}
		})
	}
}

func TestChartCustomSkillsExtendPackagedSkills(t *testing.T) {
	image := "ghcr.io/example/skills@sha256:" + strings.Repeat("a", 64)
	custom := map[string]any{"name": "custom-review", "source": map[string]any{"oci": image, "path": "custom/review"}}
	values, err := json.Marshal(map[string]any{
		"skills":         map[string]any{"image": image},
		"agentTemplates": map[string]any{"review": map[string]any{"spec": map[string]any{"skills": []any{custom}}}},
	})
	require.NoError(t, err)
	resources := renderOverrides(t, string(values))
	expected := []any{custom}
	for _, name := range selectedSkillNames(t, "review") {
		expected = append(expected, map[string]any{"name": name, "source": map[string]any{"oci": image, "path": "agents/review/" + name}})
	}
	require.Greater(t, len(expected), 1, "fixture must exercise packaged and custom skills together")
	require.Equal(t, expected, find(t, resources, "AgentTemplate", "trial-review").Spec["skills"])
	validateTemplateSchemas(t, resources)
	binary := helmBinary
	custom["name"] = "code-review"
	values, err = json.Marshal(map[string]any{
		"skills":         map[string]any{"image": image},
		"agentTemplates": map[string]any{"review": map[string]any{"spec": map[string]any{"skills": []any{custom}}}},
	})
	require.NoError(t, err)
	rejectTools(t, binary, string(values), "agentTemplates.review has duplicate skill code-review")
}

func TestChartBriquettesMCPEndpointDerivationAndOverride(t *testing.T) {
	t.Run("derived", func(t *testing.T) {
		resources := renderOverrides(t, `
briquettes:
  origin: https://alternate-briquettes.example
  actorJwt:
    audiences: [alternate-briquettes, audit]
`)
		server := find(t, resources, "RemoteMCPServer", "trial-briquettes")
		require.Equal(t, "https://alternate-briquettes.example/mcp", server.Spec["url"])
		require.Equal(t, map[string]any{"audiences": []any{"alternate-briquettes", "audit", "kagent-agent-info"}}, server.Spec["actorJwt"])
	})
	t.Run("explicit", func(t *testing.T) {
		resources := renderOverrides(t, `
briquettes:
  origin: https://alternate-briquettes.example
  actorJwt:
    audiences: [alternate-briquettes]
mcpServers:
  briquettes:
    briquettesEndpoint: false
    spec:
      url: https://external-briquettes.example/custom-mcp
      actorJwt:
        audiences: [external-briquettes]
`)
		server := find(t, resources, "RemoteMCPServer", "trial-briquettes")
		require.Equal(t, "https://external-briquettes.example/custom-mcp", server.Spec["url"])
		require.Equal(t, map[string]any{"audiences": []any{"external-briquettes"}}, server.Spec["actorJwt"])
	})
}

func fluxExampleValues(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "examples", "flux", "briquettes.yaml"))
	require.NoError(t, err)
	release := find(t, decodeResources(t, body), "HelmRelease", "briquettes")
	values, ok := release.Spec["values"].(map[string]any)
	require.True(t, ok, "Flux example must supply chart values")
	data, err := json.Marshal(values)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "flux-values.json")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

func TestChartFluxExample(t *testing.T) {
	values := fluxExampleValues(t)
	helm(t, "lint", "--strict", "briquettes", "-f", values)
	resources := decodeResources(t, helm(t, "template", "example", "briquettes", "--namespace", "example", "-f", values))
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		bindings := templateMCPBindings(t, resources, "example-"+role)
		require.Equal(t, []any{"resolve-library-id", "query-docs"}, bindings["example-context7"]["tools"])
	}
}
