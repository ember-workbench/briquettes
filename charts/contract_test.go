package charts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/ember-workbench/briquettes/internal/config"
)

type resource struct {
	Rules      []struct{ Resources, Verbs []string } `yaml:"rules"`
	APIVersion string                                `yaml:"apiVersion"`
	Kind       string                                `yaml:"kind"`
	Metadata   struct {
		Name        string            `yaml:"name"`
		Namespace   string            `yaml:"namespace"`
		Labels      map[string]string `yaml:"labels"`
		Annotations map[string]string `yaml:"annotations"`
	} `yaml:"metadata"`
	Spec map[string]any    `yaml:"spec"`
	Data map[string]string `yaml:"data"`
}

func helm(t *testing.T, args ...string) []byte {
	t.Helper()
	binary := helmBinary
	cmd := exec.CommandContext(t.Context(), binary, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, "%s", stderr.String())
	return out
}

func render(t *testing.T, release, namespace string, extra ...string) []resource {
	t.Helper()
	args := []string{"template", release, "briquettes", "--namespace", namespace, "-f", "testdata/direct.yaml"}
	args = append(args, extra...)
	return decodeResources(t, helm(t, args...))
}

func decodeResources(t *testing.T, output []byte) []resource {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(output))
	var resources []resource
	for {
		var r resource
		err := decoder.Decode(&r)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if r.Kind != "" {
			resources = append(resources, r)
		}
	}
	return resources
}

func find(t *testing.T, resources []resource, kind, name string) resource {
	t.Helper()
	for _, r := range resources {
		if r.Kind == kind && r.Metadata.Name == name {
			return r
		}
	}
	t.Fatalf("missing %s %s", kind, name)
	return resource{}
}

func TestChartTeamAndBindings(t *testing.T) {
	for _, gateway := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "gateway"}[gateway], func(t *testing.T) {
			var flags []string
			if gateway {
				flags = []string{"-f", "testdata/gateway.yaml"}
			}
			resources := render(t, "briquettes", "briquettes", flags...)
			cfg, err := config.Load(strings.NewReader(find(t, resources, "ConfigMap", "briquettes-config").Data["briquettes.yaml"]))
			require.NoError(t, err)
			require.Len(t, cfg.Teams["repository-delivery"].Experts, 4)
			require.Equal(t, "foreman", cfg.Teams["repository-delivery"].Foreman)
			require.Equal(t, "briquettes-sandbox", cfg.Repositories["demo"].Sandbox)
			agents := 0
			for _, r := range resources {
				if r.Kind == "Agent" {
					agents++
				}
				require.NotEqual(t, "CustomResourceDefinition", r.Kind)
			}
			require.Equal(t, 5, agents)
			for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
				name := "briquettes-" + role
				agent := find(t, resources, "Agent", role)
				require.Equal(t, "briquettes", agent.Metadata.Namespace)
				require.Equal(t, map[string]any{"ref": map[string]any{"name": name}}, agent.Spec["template"])
				harnessName := name
				if role == "spec" || role == "implement" || role == "review" {
					harnessName = "briquettes-codex"
				}
				require.Equal(t, map[string]any{"name": harnessName}, agent.Spec["harnessRef"])
				template := find(t, resources, "AgentTemplate", name)
				modelRef := template.Spec["modelConfig"].(map[string]any)["name"].(string)
				find(t, resources, "ModelConfig", modelRef)
				require.Equal(t, map[string]any{"name": name, "key": "system-prompt"}, template.Spec["systemPromptFrom"])
				source, err := os.ReadFile(filepath.Join("briquettes", "files", "agents", role+".md"))
				require.NoError(t, err)
				require.Equal(t, string(source), find(t, resources, "ConfigMap", name).Data["system-prompt"])
				harness := find(t, resources, "Harness", harnessName)
				substrate := harness.Spec["substrate"].(map[string]any)
				require.Equal(t, map[string]any{"name": "briquettes-agents-pool"}, substrate["workerPoolRef"])
				if role == "platform" {
					require.Contains(t, cfg.Teams["repository-delivery"].Experts, role)
					continue
				}
				tools := template.Spec["tools"].([]any)[0].(map[string]any)["mcp"].(map[string]any)
				require.Equal(t, map[string]any{"kind": "RemoteMCPServer", "name": "briquettes-briquettes"}, tools["server"])
				if role == "foreman" {
					require.Equal(t, []any{"br_list_repositories", "br_find_work_items", "br_get_work_item", "br_list_experts", "br_send_expert_message", "br_get_expert_response", "br_complete_work_item", "br_request_sandbox", "br_get_sandbox", "br_sandbox_read_file", "br_sandbox_list_files", "br_sandbox_grep_file"}, tools["tools"])
				} else {
					require.Equal(t, []any{"br_get_sandbox", "br_sandbox_read_file", "br_sandbox_list_files", "br_sandbox_grep_file", "br_sandbox_write_file", "br_sandbox_edit_file", "br_sandbox_bash", "br_sandbox_read_command", "br_sandbox_cancel_command"}, tools["tools"])
					require.Contains(t, harness.Spec, "codex")
					require.Contains(t, cfg.Teams["repository-delivery"].Experts, role)
				}
			}
			find(t, resources, "Deployment", "briquettes")
			find(t, resources, "WorkerPool", "briquettes-agents-pool")
			github := find(t, resources, "EgressPolicy", "briquettes-github")
			auth := github.Spec["destinations"].([]any)[0].(map[string]any)["rules"].([]any)[0].(map[string]any)
			require.Equal(t, map[string]any{"name": "github-credentials", "key": "token"}, auth["secretKeyRef"])
			model := find(t, resources, "ModelConfig", "briquettes-coding")
			if gateway {
				require.Equal(t, map[string]any{"audiences": []any{"example-gateway"}}, model.Spec["actorJwt"])
				require.NotContains(t, model.Spec, "apiKeySecret")
			} else {
				require.Equal(t, "model-credentials", model.Spec["apiKeySecret"])
			}
		})
	}
}

func TestSandboxGitAuthentication(t *testing.T) {
	resources := render(t, "trial", "other", "--set-string", "git.githubCredentials.key=git-auth", "--set-string", "repositories.other.url=https://git.example.com/team/repo.git", "--set-string", "repositories.other.team=repository-delivery")
	destinations := find(t, resources, "EgressPolicy", "trial-git").Spec["destinations"].([]any)
	require.ElementsMatch(t, []any{
		map[string]any{"origin": "https://github.com", "rules": []any{map[string]any{
			"header": "Authorization", "secretKeyRef": map[string]any{"name": "github-credentials", "key": "git-auth"},
		}}},
		map[string]any{"origin": "https://git.example.com"},
	}, destinations)
	sandbox := find(t, resources, "SandboxTemplate", "trial-sandbox")
	env := sandbox.Spec["env"].([]any)
	require.Contains(t, env, map[string]any{"name": "GIT_CONFIG_COUNT", "value": "1"})
	require.Contains(t, env, map[string]any{"name": "GIT_CONFIG_KEY_0", "value": "http.https://github.com/.extraHeader"})
	require.Contains(t, env, map[string]any{"name": "GIT_CONFIG_VALUE_0", "value": "Authorization: Basic kagent-credential-injected"})
	require.Contains(t, sandbox.Spec["egressPolicyRefs"], map[string]any{"name": "trial-git"})
}

func TestPlatformAgentUsesOllamaAndReadOnlyPlatformTools(t *testing.T) {
	resources := render(t, "trial", "other", "-f", "testdata/gateway.yaml")
	agent := find(t, resources, "Agent", "platform")
	require.ElementsMatch(t, []any{
		map[string]any{"name": "trial-ollama"},
	}, agent.Spec["egressPolicyRefs"])

	template := find(t, resources, "AgentTemplate", "trial-platform")
	require.Equal(t, map[string]any{"name": "trial-glm-5-3-flash"}, template.Spec["modelConfig"])
	model := find(t, resources, "ModelConfig", "trial-glm-5-3-flash")
	require.Equal(t, map[string]any{
		"model":          "glm-5.3-flash",
		"provider":       "Ollama",
		"defaultHeaders": map[string]any{"Authorization": "Bearer kagent-credential-injected"},
		"ollama":         map[string]any{"host": "https://gateway.example.com/llm/ollama"},
	}, model.Spec)
	providerPolicy := find(t, resources, "EgressPolicy", "trial-ollama")
	require.Equal(t, []any{map[string]any{
		"origin": "https://gateway.example.com",
		"rules": []any{map[string]any{
			"header": "Authorization", "prefix": "Bearer ",
			"actorJwt": map[string]any{"audiences": []any{"example-gateway"}},
		}},
	}}, providerPolicy.Spec["destinations"])

	harness := find(t, resources, "Harness", "trial-platform")
	require.NotContains(t, harness.Spec, "codex")
	require.NotContains(t, harness.Spec, "workload")
	require.Equal(t, map[string]any{"compaction": map[string]any{
		"compactionInterval": 4, "overlapSize": 1, "tokenThreshold": 108000, "eventRetentionSize": 24,
		"summarizer": map[string]any{"modelConfigRef": map[string]any{"name": "trial-gpt-6-luna"}},
	}}, harness.Spec["kagent"])

	bindings := template.Spec["tools"].([]any)
	require.Len(t, bindings, 3)
	allowlist := map[string][]any{
		"trial-briquettes": {"br_get_sandbox", "br_sandbox_read_file", "br_sandbox_list_files", "br_sandbox_grep_file"},
		"trial-kubernetes": {
			"k8s_get_resources", "k8s_get_resource_yaml", "k8s_describe_resource",
			"k8s_get_events", "k8s_get_pod_logs", "k8s_get_available_api_resources",
			"helm_list_releases", "helm_get_release", "prometheus_query_tool",
			"prometheus_query_range_tool", "prometheus_targets_tool",
		},
		"trial-grafana": {
			"search_dashboards", "get_dashboard_summary", "get_dashboard_panel_queries",
			"list_datasources", "query_prometheus", "query_loki_logs", "query_loki_stats",
			"tempo_get-trace", "tempo_traceql-search",
		},
	}
	for _, binding := range bindings {
		mcp := binding.(map[string]any)["mcp"].(map[string]any)
		server := mcp["server"].(map[string]any)
		require.Equal(t, "RemoteMCPServer", server["kind"])
		name := server["name"].(string)
		require.Equal(t, allowlist[name], mcp["tools"])
		require.Equal(t, "other", find(t, resources, "RemoteMCPServer", name).Metadata.Namespace)
		delete(allowlist, name)
	}
	require.Empty(t, allowlist)
	kubernetes := find(t, resources, "RemoteMCPServer", "trial-kubernetes")
	require.Equal(t, "http://kagent-tools.kagent.svc.cluster.local:8084/mcp", kubernetes.Spec["url"])
	grafana := find(t, resources, "RemoteMCPServer", "trial-grafana")
	require.Equal(t, "https://gateway.example.com/mcp/grafana", grafana.Spec["url"])
	require.Equal(t, map[string]any{"audiences": []any{"example-gateway"}}, grafana.Spec["actorJwt"])
}

func TestChartUsesTheRepositoryTeamsConfiguredExperts(t *testing.T) {
	resources := render(t, "trial", "other",
		"--set-string", "repositories.demo.team=incident-response",
		"--set-string", "teams.incident-response.name=Incident response",
		"--set-string", "teams.incident-response.foreman=incident-foreman",
		"--set-string", "teams.incident-response.experts.security.description=Investigate security findings")
	cfg, err := config.Load(strings.NewReader(find(t, resources, "ConfigMap", "trial-config").Data["briquettes.yaml"]))
	require.NoError(t, err)
	team, ok := cfg.RepositoryTeam("demo")
	require.True(t, ok)
	require.Equal(t, "incident-foreman", team.Foreman)
	require.Equal(t, map[string]config.Expert{"security": {Description: "Investigate security findings"}}, team.Experts)
}

func TestChartOverrides(t *testing.T) {
	resources := render(t, "trial", "other", "--set-string", "agentTemplates.spec.spec.systemPrompt=Custom instructions", "--set-string", "models.coding.spec.model=another-model")
	cfg, err := config.Load(strings.NewReader(find(t, resources, "ConfigMap", "trial-config").Data["briquettes.yaml"]))
	require.NoError(t, err)
	require.Contains(t, cfg.Teams["repository-delivery"].Experts, "spec")
	require.Equal(t, "foreman", cfg.Teams["repository-delivery"].Foreman)
	require.Equal(t, "Custom instructions", find(t, resources, "AgentTemplate", "trial-spec").Spec["systemPrompt"])
	require.Equal(t, "another-model", find(t, resources, "ModelConfig", "trial-coding").Spec["model"])
	for _, r := range resources {
		require.Equal(t, "other", r.Metadata.Namespace)
	}
}

func TestChartSandboxEgress(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flags   []string
		origins []string
	}{
		{
			name: "defaults",
			origins: []string{
				"https://registry.npmjs.org",
				"https://service-13.example.invalid",
				"https://service-19.example.invalid",
				"https://service-18.example.invalid",
				"https://github.com",
				"https://api.github.com",
				"https://codeload.github.com",
				"https://raw.githubusercontent.com",
				"https://release-assets.githubusercontent.com",
			},
		},
		{
			name:    "replacement",
			flags:   []string{"--set-json", `sandbox.egressOrigins=["https://registry.example.com"]`},
			origins: []string{"https://registry.example.com"},
		},
		{
			name:  "disabled",
			flags: []string{"--set-json", "sandbox.egressOrigins=[]"},
		},
		{
			name:    "duplicates",
			flags:   []string{"--set-json", `sandbox.egressOrigins=["https://registry.example.com","https://registry.example.com"]`},
			origins: []string{"https://registry.example.com"},
		},
		{
			name:    "http-port-and-wildcard",
			flags:   []string{"--set-json", `sandbox.egressOrigins=["http://registry.example.com:8080","https://*.example.com"]`},
			origins: []string{"http://registry.example.com:8080", "https://*.example.com"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags := append([]string{"--set-string", "egressPolicyRefs.sandbox[0]=custom-egress"}, tc.flags...)
			resources := render(t, "trial", "other", flags...)
			refs := find(t, resources, "SandboxTemplate", "trial-sandbox").Spec["egressPolicyRefs"].([]any)
			expectedRefs := []any{map[string]any{"name": "trial-git"}}
			if len(tc.origins) > 0 {
				expectedRefs = append(expectedRefs, map[string]any{"name": "trial-sandbox-egress"})
				policy := find(t, resources, "EgressPolicy", "trial-sandbox-egress")
				require.Equal(t, "other", policy.Metadata.Namespace)
				var destinations []any
				for _, origin := range tc.origins {
					destinations = append(destinations, map[string]any{"origin": origin})
				}
				require.Equal(t, destinations, policy.Spec["destinations"])
			} else {
				for _, r := range resources {
					if r.Kind == "EgressPolicy" {
						require.NotEqual(t, "trial-sandbox-egress", r.Metadata.Name)
					}
				}
			}
			expectedRefs = append(expectedRefs, map[string]any{"name": "custom-egress"})
			require.Equal(t, expectedRefs, refs)
			require.Equal(t, []any{map[string]any{
				"origin": "https://github.com",
				"rules": []any{map[string]any{
					"header":       "Authorization",
					"secretKeyRef": map[string]any{"name": "github-credentials", "key": "git-authorization"},
				}},
			}}, find(t, resources, "EgressPolicy", "trial-git").Spec["destinations"])
			for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
				agentRefs, _ := find(t, resources, "Agent", role).Spec["egressPolicyRefs"].([]any)
				require.NotContains(t, agentRefs, map[string]any{"name": "trial-sandbox-egress"})
			}
		})
	}
}

func selectedSkillNames(t *testing.T, role string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join("..", "skills", "agents", role))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err, "agent %s", role)
	var names []string
	for _, entry := range entries {
		require.NotZero(t, entry.Type()&os.ModeSymlink, "agent selection %s/%s must be a symlink", role, entry.Name())
		imagePath := "agents/" + role + "/" + entry.Name()
		link, err := os.Readlink(filepath.Join("..", "skills", imagePath))
		require.NoError(t, err, "skill %s", imagePath)
		require.False(t, filepath.IsAbs(link), "skill %s must use a relative link", imagePath)
		target, err := filepath.EvalSymlinks(filepath.Join("..", "skills", imagePath))
		require.NoError(t, err, "skill %s", imagePath)
		relative, err := filepath.Rel(filepath.Join("..", "skills"), target)
		require.NoError(t, err, "skill %s", imagePath)
		require.NotEqual(t, "..", relative)
		require.False(t, strings.HasPrefix(relative, ".."+string(filepath.Separator)))
		data, err := os.ReadFile(filepath.Join(target, "SKILL.md"))
		require.NoError(t, err, "skill %s", imagePath)
		parts := strings.SplitN(string(data), "---", 3)
		require.Len(t, parts, 3)
		var metadata struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &metadata))
		require.Equal(t, entry.Name(), metadata.Name)
		require.NotEmpty(t, metadata.Description, "skill %s needs a description", imagePath)
		names = append(names, entry.Name())
	}
	return names
}

func TestChartSkills(t *testing.T) {
	for _, tc := range []struct{ name, image string }{
		{name: "without-image"},
		{name: "with-image", image: "ghcr.io/example/skills@sha256:" + strings.Repeat("a", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var flags []string
			if tc.image != "" {
				flags = []string{"--set-string", "skills.image=" + tc.image}
			}
			resources := render(t, "trial", "other", flags...)
			for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
				t.Run(role, func(t *testing.T) {
					template := find(t, resources, "AgentTemplate", "trial-"+role)
					if tc.image == "" {
						require.NotContains(t, template.Spec, "skills")
						return
					}
					names := selectedSkillNames(t, role)
					if len(names) == 0 {
						require.NotContains(t, template.Spec, "skills")
						return
					}
					var expected []any
					for _, name := range names {
						expected = append(expected, map[string]any{
							"name":   name,
							"source": map[string]any{"oci": tc.image, "path": "agents/" + role + "/" + name},
						})
					}
					require.LessOrEqual(t, len(expected), 50, "pinned kagent skill binding limit")
					require.Equal(t, expected, template.Spec["skills"])
				})
			}
		})
	}
}

func TestChartSkillSelectionChanges(t *testing.T) {
	// Exercise adding and removing a link without changing any binding configuration.
	for _, selection := range []struct {
		name   string
		remove bool
	}{
		{name: "added"},
		{name: "removed", remove: true},
	} {
		t.Run(selection.name, func(t *testing.T) {
			root := t.TempDir()
			chart := filepath.Join(root, "chart")
			require.NoError(t, os.MkdirAll(filepath.Join(chart, "templates"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "skills", "agents", "implement"), 0o755))
			skill := filepath.Join(root, "skills", "shared", "new-skill")
			require.NoError(t, os.MkdirAll(skill, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: new-skill\ndescription: New skill\n---\n"), 0o644))
			require.NoError(t, os.Symlink("../../shared/new-skill", filepath.Join(root, "skills", "agents", "implement", "new-skill")))
			require.NoError(t, os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: test\nversion: 0.1.0\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(chart, "values.yaml"), []byte(`skills:
  image: ghcr.io/example/skills@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
agentTemplates:
  foreman: {spec: {}, skillSet: foreman}
  spec: {spec: {}, skillSet: spec}
  implement: {spec: {}, skillSet: implement}
  review: {spec: {}, skillSet: review}
  platform: {spec: {}, skillSet: platform}
`), 0o644))
			template, err := os.ReadFile(filepath.Join("briquettes", "templates", "agent-templates.yaml"))
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(chart, "templates", "agents.yaml"), template, 0o644))
			toolHelpers, err := os.ReadFile(filepath.Join("briquettes", "templates", "_tools.tpl"))
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(chart, "templates", "_tools.tpl"), toolHelpers, 0o644))
			helpers := `{{- define "br.name" -}}test{{- end -}}
{{- define "br.kagentAPI" -}}kagent.dev/v1alpha3{{- end -}}
{{- define "br.agentRoles" -}}{{ list "foreman" "spec" "implement" "review" "platform" | toYaml -}}{{- end -}}
{{- define "br.labels" -}}{}{{- end -}}
{{- define "br.prune" -}}{{- end -}}
{{- define "br.resourceMetadata" -}}labels: {}{{- end -}}
`
			require.NoError(t, os.WriteFile(filepath.Join(chart, "templates", "_helpers.tpl"), []byte(helpers), 0o644))
			if selection.remove {
				require.NoError(t, os.Remove(filepath.Join(root, "skills", "agents", "implement", "new-skill")))
			}
			cmd := exec.CommandContext(t.Context(), "bash", "../scripts/prepare-chart.sh", "--chart", chart, "--skills", filepath.Join(root, "skills"))
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			helm(t, "package", chart, "--destination", root)
			for _, tc := range []struct{ name, path string }{
				{name: "source", path: chart},
				{name: "packaged", path: filepath.Join(root, "test-0.1.0.tgz")},
			} {
				t.Run(tc.name, func(t *testing.T) {
					resources := decodeResources(t, helm(t, "template", "test", tc.path))
					for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
						t.Run(role, func(t *testing.T) {
							template := find(t, resources, "AgentTemplate", "test-"+role)
							if role != "implement" || selection.remove {
								require.NotContains(t, template.Spec, "skills", "empty selections must omit skills")
								return
							}
							require.Equal(t, []any{map[string]any{
								"name": "new-skill",
								"source": map[string]any{
									"oci":  "ghcr.io/example/skills@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
									"path": "agents/implement/new-skill",
								},
							}}, template.Spec["skills"])
						})
					}
				})
			}

		})
	}
}

func TestChartSkillsRegistryOverride(t *testing.T) {
	for _, row := range []struct{ image, registry, want string }{
		{"ghcr.io/example-org/project-22@sha256:" + strings.Repeat("a", 64), "service-16.example.invalid:5000", "service-16.example.invalid:5000/example-org/project-22@sha256:" + strings.Repeat("a", 64)},
		{"ghcr.io/example-org/project-22@sha256:" + strings.Repeat("b", 64), "service-16.example.invalid:5000", "service-16.example.invalid:5000/example-org/project-22@sha256:" + strings.Repeat("b", 64)},
		{"mirror.example/custom/skills@sha256:" + strings.Repeat("c", 64), "localhost:5001", "localhost:5001/custom/skills@sha256:" + strings.Repeat("c", 64)},
	} {
		resources := render(t, "trial", "other", "--set-string", "skills.image="+row.image, "--set-string", "skills.registry="+row.registry)
		for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
			template := find(t, resources, "AgentTemplate", "trial-"+role)
			bindings, exists := template.Spec["skills"]
			if !exists {
				continue
			}
			for _, skill := range bindings.([]any) {
				source := skill.(map[string]any)["source"].(map[string]any)
				require.Equal(t, row.want, source["oci"])
			}
		}
	}
	resources := render(t, "trial", "other", "--set-string", "skills.registry=service-16.example.invalid")
	require.NotContains(t, find(t, resources, "AgentTemplate", "trial-implement").Spec, "skills")
	require.NotContains(t, find(t, resources, "AgentTemplate", "trial-foreman").Spec, "skills")
	require.NotContains(t, find(t, resources, "AgentTemplate", "trial-spec").Spec, "skills")
	require.NotContains(t, find(t, resources, "AgentTemplate", "trial-review").Spec, "skills")
}

func TestChartRejectsInvalidConfiguration(t *testing.T) {
	binary := helmBinary
	for _, row := range []struct{ flag, want string }{
		{"briquettes.databaseUrlSecret.name=", "/briquettes/databaseUrlSecret/name"},
		{"briquettes.databaseUrlSecret.key=", "/briquettes/databaseUrlSecret/key"},
		{"briquettes.databaseUrlSecret.key=invalid/key", "/briquettes/databaseUrlSecret/key"},
		{"briquettes.origin=", "/briquettes/origin"},
		{"briquettes.origin=http://briquettes.example.com", "/briquettes/origin"},
		{"briquettes.authentication.browserOrigin=", "/briquettes/authentication/browserOrigin"},
		{"briquettes.authentication.githubOrganization=", "/briquettes/authentication/githubOrganization"},
		{"briquettes.authentication.githubTeam=", "/briquettes/authentication/githubTeam"},
		{"briquettes.authentication.githubClientID=", "/briquettes/authentication/githubClientID"},
		{"briquettes.authentication.credentialsSecret=", "/briquettes/authentication/credentialsSecret"},
		{"briquettes.authentication.sessionLifetime=", "/briquettes/authentication/sessionLifetime"},
		{"briquettes.authentication.sessionIdleTimeout=", "/briquettes/authentication/sessionIdleTimeout"},
		{"briquettes.authentication.actorIssuer=", "/briquettes/authentication/actorIssuer"},
		{"briquettes.authentication.callbackIssuer=", "/briquettes/authentication/callbackIssuer"},
		{"briquettes.authentication.browserOrigin=https://BRIQUETTES.EXAMPLE.COM:443", "must be distinct HTTPS origins"},
		{"poolAssignments.agents=missing", "unknown pool"},
		{"poolAssignments.sandbox=missing", "unknown pool"},
		{"sandbox.image=", "/sandbox/image"},
		{"workerPools.agents.template.affinity.nodeAffinity={}", "affinity"},
		{"workerPools.agents.template.resources.limits.memory=true", "memory"},
		{"workerPools.agents.template.tolerations[0].operator=invalid", "operator"},
		{"workerPools.agents.template.labels.ate\\.dev/reserved=value", "reserves ate.dev"},
		{"workerPools.agents.template.serviceAccountName=shared,workerPools.sandboxes.template.serviceAccountName=shared", "duplicate managed ServiceAccount"},
		{"briquettes.env[0].name=BRIQUETTES_DATABASE_URL,briquettes.env[0].value=other", "chart-owned variable"},
		{"briquettes.volumes[0].name=config", "reserves config"},
		{"briquettes.volumeMounts[0].name=other,briquettes.volumeMounts[0].mountPath=/app", "configuration mount"},
		{"briquettes.securityContext.unknown=true", "unknown"},
		{"briquettes.strategy.type=Recreate", "rollingUpdate"},
		{"service.nodePort=30080", "nodePort"},
		{"replicaCount=2", "replicaCount"},
		{"agentTemplates.spec.spec.modelConfig.name=missing", "unknown models reference"},
		{"agents.spec.harnessRef.name=missing", "unknown harnesses reference"},
		{"models.coding.spec.openAI.reasoningEffort=medium", "Codex"},
		{"workerPools.agents.replicas=-1", "/workerPools/agents/replicas"},
		{"workerPools.agents.existingRef.namespace=shared-workers", "/workerPools/agents/existingRef"},
		{"workerPools.agents.existingRef.name=", "/workerPools/agents/existingRef/name"},
		{"workerPools.agents.existingRef.namespace=shared/workers", "/workerPools/agents/existingRef/namespace"},
		{"workerPools.agents.existingRef.name=UPPERCASE", "/workerPools/agents/existingRef/name"},
		{"skills.image=ghcr.io/example/skills:latest", "/skills/image"},
		{"skills.registry=https://service-16.example.invalid", "/skills/registry"},
		{"skills.registry=service-16.example.invalid/path", "/skills/registry"},
		{"harnesses.foreman.spec.kagent.compaction.summarizer.promptTemplate=missing placeholder", "/harnesses/foreman/spec/kagent/compaction/summarizer/promptTemplate"},
		{"sandbox.egressOrigins[0]=ssh://github.com", "/sandbox/egressOrigins/0"},
		{"sandbox.egressOrigins[0]=https://registry.npmjs.org/path", "/sandbox/egressOrigins/0"},
		{"sandbox.egressOrigins[0]=https://registry.npmjs.org?query", "/sandbox/egressOrigins/0"},
		{"sandbox.egressOrigins[0]=https://registry.npmjs.org#fragment", "/sandbox/egressOrigins/0"},
		{"sandbox.egressOrigins[0]=https://user:contact-33@example.invalid", "/sandbox/egressOrigins/0"},
		{"sandbox.egressOrigins[0]=https://registry.npmjs.org:65536", "/sandbox/egressOrigins/0"},
	} {
		t.Run(row.flag, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), binary, "template", "trial", "briquettes", "-f", "testdata/direct.yaml", "--set", row.flag).CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(out), row.want)
		})
	}
}

func TestPackagedChartRelease(t *testing.T) {
	dir := t.TempDir()
	helm(t, "package", "briquettes", "--destination", dir, "--version", "0.999.0", "--app-version", "0.999.0")
	archive := filepath.Join(dir, "briquettes-0.999.0.tgz")
	f, err := os.Open(archive)
	require.NoError(t, err)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(tr)
		require.NoError(t, err)
		files[h.Name] = body
	}
	require.Contains(t, files, "briquettes/files/agents/LICENSE.warp")
	require.Contains(t, files, "briquettes/files/agents/compaction.md")
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		require.Contains(t, files, "briquettes/files/agents/"+role+".md")
	}
	var metadata map[string]any
	require.NoError(t, yaml.Unmarshal(files["briquettes/Chart.yaml"], &metadata))
	require.Equal(t, "0.999.0", metadata["version"])
	require.Equal(t, "0.999.0", metadata["appVersion"])
	output := helm(t, "template", "trial", archive, "-f", "testdata/direct.yaml")
	require.Contains(t, string(output), "ghcr.io/ember-workbench/briquettes:0.999.0")
	image := "ghcr.io/example/skills@sha256:" + strings.Repeat("a", 64)
	packaged := decodeResources(t, helm(t, "template", "trial", archive, "-f", "testdata/direct.yaml", "--set-string", "skills.image="+image))
	source := render(t, "trial", "default", "--set-string", "skills.image="+image)
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		t.Run(role, func(t *testing.T) {
			expected := find(t, source, "AgentTemplate", "trial-"+role)
			actual := find(t, packaged, "AgentTemplate", "trial-"+role)
			require.Equal(t, expected.Spec["skills"], actual.Spec["skills"], "packaging must preserve discovered skill selections")
		})
	}

	for name := range files {
		require.False(t, strings.HasPrefix(name, "briquettes/files/skills/"), "skill payload must remain in the OCI image: %s", name)
	}
	require.Contains(t, files, "briquettes/files/skill-bindings.json")

	// Helm stores base64(gzip(JSON release)) in a Kubernetes Secret. Check that
	// representation, rather than the compressed chart archive alone.
	release := helm(t, "install", "trial", archive,
		"--dry-run=client", "--disable-openapi-validation", "--kubeconfig", os.DevNull,
		"--output", "json", "-f", "testdata/direct.yaml", "--set-string", "skills.image="+image)
	var compact, compressed bytes.Buffer
	require.NoError(t, json.Compact(&compact, release))
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	require.NoError(t, err)
	_, err = writer.Write(compact.Bytes())
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	encodedSize := base64.StdEncoding.EncodedLen(compressed.Len())
	require.LessOrEqual(t, encodedSize, 1048576, "Helm release must fit the Kubernetes Secret data limit")
	t.Logf("Helm release record: %d bytes", encodedSize)

}

func TestChartPreservesStringScalars(t *testing.T) {
	// Untyped decoding exposes implicit booleans instead of coercing them into Go string fields.
	output := helm(t, "template", "true", "briquettes", "--namespace", "false", "-f", "testdata/direct.yaml")
	decoder := yaml.NewDecoder(strings.NewReader(string(output)))
	for {
		var r map[string]any
		err := decoder.Decode(&r)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		metadata := r["metadata"].(map[string]any)
		require.IsType(t, "", metadata["name"], "metadata.name must stay a string")
		require.Equal(t, "false", metadata["namespace"])
		if r["kind"] == "Service" {
			selector := r["spec"].(map[string]any)["selector"].(map[string]any)
			require.Equal(t, "true", selector["app.kubernetes.io/instance"])
		}
	}
}

func TestChartForemanCompaction(t *testing.T) {
	resources := render(t, "briquettes", "briquettes")
	harness := find(t, resources, "Harness", "briquettes-foreman")
	compaction := harness.Spec["kagent"].(map[string]any)["compaction"].(map[string]any)
	require.Equal(t, 590000, compaction["tokenThreshold"])
	require.Equal(t, 32, compaction["eventRetentionSize"])
	require.NotContains(t, compaction, "compactionInterval", "routine turns should not wait for a summary after the answer")
	require.NotContains(t, compaction, "overlapSize")
	require.NotNil(t, compaction["summarizer"], "foreman must receive the bundled compaction prompt")
	summarizer := compaction["summarizer"].(map[string]any)
	source, err := os.ReadFile(filepath.Join("briquettes", "files", "agents", "compaction.md"))
	require.NoError(t, err)
	require.Equal(t, string(source), summarizer["promptTemplate"])
	require.Contains(t, summarizer["promptTemplate"], "{conversation_history}")
	require.NotContains(t, summarizer, "modelConfigRef", "an unset compaction model uses the foreman's model")

	resources = render(t, "briquettes", "briquettes", "--set-string", "harnesses.foreman.spec.kagent.compaction.summarizer.promptTemplate=Keep decisions {conversation_history}", "--set-string", "harnesses.foreman.spec.kagent.compaction.summarizer.modelConfigRef.name=coordinator")
	harness = find(t, resources, "Harness", "briquettes-foreman")
	compaction = harness.Spec["kagent"].(map[string]any)["compaction"].(map[string]any)
	summarizer = compaction["summarizer"].(map[string]any)
	require.Equal(t, "Keep decisions {conversation_history}", summarizer["promptTemplate"])
	require.Equal(t, map[string]any{"name": "briquettes-coordinator"}, summarizer["modelConfigRef"])
}

func TestChartZeroReplicas(t *testing.T) {
	resources := render(t, "briquettes", "briquettes", "--set", "briquettes.replicas=0", "--set", "workerPools.agents.replicas=0")
	require.Equal(t, 0, find(t, resources, "Deployment", "briquettes").Spec["replicas"])
	require.Equal(t, 0, find(t, resources, "WorkerPool", "briquettes-agents-pool").Spec["replicas"])
}

func TestChartLabelsAndStableSelectors(t *testing.T) {
	resources := render(t, "briquettes", "briquettes")
	for _, r := range resources {
		require.Equal(t, "briquettes", r.Metadata.Labels["app.kubernetes.io/name"], "%s/%s", r.Kind, r.Metadata.Name)
		require.Equal(t, "briquettes", r.Metadata.Labels["app.kubernetes.io/instance"])
		require.Equal(t, "Helm", r.Metadata.Labels["app.kubernetes.io/managed-by"])
		require.Equal(t, "briquettes-0.0.0-dev", r.Metadata.Labels["helm.sh/chart"])
		require.Equal(t, "0.0.0-dev", r.Metadata.Labels["app.kubernetes.io/version"])
	}
	selector := map[string]any{"app.kubernetes.io/name": "briquettes", "app.kubernetes.io/instance": "briquettes"}
	deployment := find(t, resources, "Deployment", "briquettes")
	require.Equal(t, selector, deployment.Spec["selector"].(map[string]any)["matchLabels"])
	require.Equal(t, selector, find(t, resources, "Service", "briquettes").Spec["selector"])
	podLabels := deployment.Spec["template"].(map[string]any)["metadata"].(map[string]any)["labels"].(map[string]any)
	for key, value := range selector {
		require.Equal(t, value, podLabels[key])
	}
	require.Equal(t, "Helm", podLabels["app.kubernetes.io/managed-by"])
	pool := find(t, resources, "WorkerPool", "briquettes-agents-pool")
	require.Equal(t, "briquettes-agents-pool", pool.Metadata.Labels["kagent.dev/worker-pool-name"])
	require.Equal(t, "true", find(t, resources, "ConfigMap", "briquettes-foreman").Metadata.Labels["kagent.dev/prompt-library"])
}

func TestChartGitHubAccess(t *testing.T) {
	for _, flags := range [][]string{nil, {"-f", "testdata/gateway.yaml"}} {
		resources := render(t, "trial", "other", flags...)
		readTools := []any{"list_pull_requests", "pull_request_read", "actions_list", "actions_get", "get_job_logs"}
		writeTools := []any{"create_pull_request", "update_pull_request"}
		allTools := append(append([]any{}, readTools...), writeTools...)
		for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
			template := find(t, resources, "AgentTemplate", "trial-"+role)
			bindings := template.Spec["tools"].([]any)
			policies, _ := find(t, resources, "Agent", role).Spec["egressPolicyRefs"].([]any)
			githubPolicy := map[string]any{"name": "trial-github"}
			if role == "platform" {
				require.NotContains(t, policies, githubPolicy)
				continue
			}
			if role == "review" {
				require.Len(t, bindings, 1)
				require.NotContains(t, policies, githubPolicy)
				continue
			}
			require.Contains(t, policies, githubPolicy)
			require.Len(t, bindings, 2)
			github := bindings[1].(map[string]any)["mcp"].(map[string]any)
			require.Equal(t, map[string]any{"kind": "RemoteMCPServer", "name": "trial-github"}, github["server"])
			if role == "foreman" {
				require.ElementsMatch(t, append(append([]any{}, readTools...), "update_pull_request"), github["tools"])
			} else {
				require.ElementsMatch(t, allTools, github["tools"])
			}
		}
		server := find(t, resources, "RemoteMCPServer", "trial-github")
		require.Contains(t, server.Spec["headersFrom"], map[string]any{"name": "Authorization", "value": "Bearer kagent-credential-injected"})

	}
}

func TestChartWorkloadConfiguration(t *testing.T) {
	resources := render(t, "trial", "other", "-f", "testdata/configurable.yaml", "--set", "briquettes.databaseUrlSecret.key=connection-string")
	pool := find(t, resources, "WorkerPool", "trial-agents-pool")
	require.Equal(t, 0, pool.Spec["replicas"])
	template := pool.Spec["template"].(map[string]any)
	require.Equal(t, map[string]any{"pool": "builds"}, template["nodeSelector"])
	require.Equal(t, "builds", template["priorityClassName"])
	require.Equal(t, "trial-agents-pool", template["serviceAccountName"])
	require.Equal(t, "6Gi", template["resources"].(map[string]any)["limits"].(map[string]any)["memory"])
	require.Len(t, template["tolerations"], 1)
	require.Contains(t, template, "nodeAffinity")
	require.Equal(t, "build", find(t, resources, "ServiceAccount", "trial-agents-pool").Metadata.Annotations["identity.example.com/role"])
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		substrate := find(t, resources, "Harness", map[string]string{"foreman": "trial-foreman", "platform": "trial-platform", "spec": "trial-codex", "implement": "trial-codex", "review": "trial-codex"}[role]).Spec["substrate"].(map[string]any)
		require.Equal(t, map[string]any{"name": "trial-sandboxes-pool"}, substrate["workerPoolRef"])
	}
	substrate := find(t, resources, "SandboxTemplate", "trial-sandbox").Spec["substrate"].(map[string]any)
	require.Equal(t, map[string]any{"name": "trial-agents-pool"}, substrate["workerPoolRef"])
	require.Equal(t, "existing-worker", find(t, resources, "WorkerPool", "trial-sandboxes-pool").Spec["template"].(map[string]any)["serviceAccountName"])
	for _, r := range resources {
		require.False(t, r.Kind == "ServiceAccount" && r.Metadata.Name == "trial-sandboxes-pool")
	}
	deployment := find(t, resources, "Deployment", "trial")
	require.Equal(t, "operations", deployment.Metadata.Annotations["example.com/owner"])
	require.Equal(t, 2, deployment.Spec["replicas"])
	require.Equal(t, map[string]any{"type": "Recreate"}, deployment.Spec["strategy"])
	pod := deployment.Spec["template"].(map[string]any)
	labels := pod["metadata"].(map[string]any)["labels"].(map[string]any)
	require.Equal(t, "platform", labels["team"])
	require.Equal(t, "trial", labels["app.kubernetes.io/instance"])
	annotations := pod["metadata"].(map[string]any)["annotations"].(map[string]any)
	require.Equal(t, "true", annotations["example.com/scrape"])
	require.NotEqual(t, "cannot-replace", annotations["checksum/config"])
	spec := pod["spec"].(map[string]any)
	require.Equal(t, "trial", spec["serviceAccountName"])
	require.Equal(t, true, spec["automountServiceAccountToken"])
	require.Equal(t, 45, spec["terminationGracePeriodSeconds"])
	require.Equal(t, map[string]any{"pool": "services", "kubernetes.io/arch": "amd64"}, spec["nodeSelector"])
	require.Contains(t, spec, "affinity")
	require.Len(t, spec["topologySpreadConstraints"], 1)
	require.Equal(t, 1000, spec["securityContext"].(map[string]any)["fsGroup"])
	container := spec["containers"].([]any)[0].(map[string]any)
	require.Equal(t, "Always", container["imagePullPolicy"])
	require.NotContains(t, container, "startupProbe")
	require.Equal(t, 7, container["readinessProbe"].(map[string]any)["periodSeconds"])
	require.Equal(t, 30, container["livenessProbe"].(map[string]any)["periodSeconds"])
	require.Equal(t, 1000, container["securityContext"].(map[string]any)["runAsUser"])
	databaseEnv := map[string]any{
		"name":      "BRIQUETTES_DATABASE_URL",
		"valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": "briquettes-cnpg-app", "key": "connection-string"}},
	}
	require.Contains(t, container["env"], databaseEnv)
	initContainers := spec["initContainers"].([]any)
	require.Len(t, initContainers, 1)
	migrate := initContainers[0].(map[string]any)
	require.Equal(t, "migrate", migrate["name"])
	require.Equal(t, []any{"migrate"}, migrate["args"])
	require.Equal(t, []any{databaseEnv}, migrate["env"])
	require.NotContains(t, migrate, "envFrom")
	for _, field := range []string{"image", "imagePullPolicy", "securityContext", "resources"} {
		require.Equal(t, container[field], migrate[field], field)
	}
	require.Contains(t, container["env"], map[string]any{"name": "EXAMPLE_SETTING", "value": "enabled"})
	require.Len(t, container["envFrom"], 1)
	require.Len(t, spec["volumes"], 2)
	require.Len(t, container["volumeMounts"], 2)
	require.Equal(t, "1Gi", container["resources"].(map[string]any)["limits"].(map[string]any)["memory"])
	service := find(t, resources, "Service", "trial")
	require.Equal(t, "NodePort", service.Spec["type"])
	require.Equal(t, "public", service.Metadata.Annotations["example.com/service"])
	require.Equal(t, "trial", service.Metadata.Labels["app.kubernetes.io/instance"])
	port := service.Spec["ports"].([]any)[0].(map[string]any)
	require.Equal(t, 8080, port["port"])
	require.Equal(t, 30080, port["nodePort"])
	require.Equal(t, "public", find(t, resources, "Ingress", "trial").Metadata.Annotations["example.com/ingress"])
}

func TestChartRenderedNativeSchemas(t *testing.T) {
	for _, row := range []struct{ kind, file string }{
		{"WorkerPool", "workerpool-v1.1.0.schema.json"},
		{"Deployment", "deployment-v1.35.0.schema.json"},
		{"Harness", "harnesses-kagent-558e3d761d8e.schema.json"},
		{"Agent", "agents-kagent-558e3d761d8e.schema.json"},
		{"AgentTemplate", "agenttemplates-kagent-558e3d761d8e.schema.json"},
		{"ModelConfig", "modelconfigs-kagent-558e3d761d8e.schema.json"},
		{"RemoteMCPServer", "remotemcpservers-kagent-558e3d761d8e.schema.json"},
		{"EgressPolicy", "egresspolicies-kagent-1.1.0.schema.json"},
	} {
		t.Run(row.kind, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", row.file))
			require.NoError(t, err)
			var document any
			require.NoError(t, json.Unmarshal(body, &document))
			compiler := jsonschema.NewCompiler()
			require.NoError(t, compiler.AddResource("schema.json", document))
			schema, err := compiler.Compile("schema.json")
			require.NoError(t, err)
			for _, flags := range [][]string{nil, {"-f", "testdata/configurable.yaml"}, {"-f", "testdata/gateway.yaml"}, {"-f", fluxExampleValues(t)}} {
				output := helm(t, append([]string{"template", "trial", "briquettes", "-f", "testdata/direct.yaml"}, flags...)...)
				decoder := yaml.NewDecoder(bytes.NewReader(output))
				for {
					var resource map[string]any
					err := decoder.Decode(&resource)
					if err == io.EOF {
						break
					}
					require.NoError(t, err)
					if resource["kind"] != row.kind {
						continue
					}
					body, err := json.Marshal(resource)
					require.NoError(t, err)
					var value any
					require.NoError(t, json.Unmarshal(body, &value))
					require.NoError(t, schema.Validate(value), "%v", resource["metadata"])
				}
			}
		})
	}
}

func TestChartPortableSandboxDefaults(t *testing.T) {
	body, err := os.ReadFile("briquettes/values.yaml")
	require.NoError(t, err)
	var values map[string]any
	require.NoError(t, yaml.Unmarshal(body, &values))
	sandbox := values["sandbox"].(map[string]any)
	require.Empty(t, sandbox["image"])
	require.Empty(t, sandbox["egressOrigins"])
	resources := render(t, "trial", "other", "--set-json", "sandbox.egressOrigins=[]")
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		substrate := find(t, resources, "Harness", map[string]string{"foreman": "trial-foreman", "platform": "trial-platform", "spec": "trial-codex", "implement": "trial-codex", "review": "trial-codex"}[role]).Spec["substrate"].(map[string]any)
		require.Equal(t, map[string]any{"name": "trial-agents-pool"}, substrate["workerPoolRef"])
	}
	require.Equal(t, map[string]any{"name": "trial-sandboxes-pool"}, find(t, resources, "SandboxTemplate", "trial-sandbox").Spec["substrate"].(map[string]any)["workerPoolRef"])
}

func TestChartSharedPoolAssignment(t *testing.T) {
	resources := render(t, "trial", "other", "--set", "poolAssignments.sandbox=agents")
	for _, role := range []string{"foreman", "spec", "implement", "review", "platform"} {
		substrate := find(t, resources, "Harness", map[string]string{"foreman": "trial-foreman", "platform": "trial-platform", "spec": "trial-codex", "implement": "trial-codex", "review": "trial-codex"}[role]).Spec["substrate"].(map[string]any)
		require.Equal(t, map[string]any{"name": "trial-agents-pool"}, substrate["workerPoolRef"])
	}
	substrate := find(t, resources, "SandboxTemplate", "trial-sandbox").Spec["substrate"].(map[string]any)
	require.Equal(t, map[string]any{"name": "trial-agents-pool"}, substrate["workerPoolRef"])
	// An unassigned definition still belongs to this release.
	find(t, resources, "WorkerPool", "trial-sandboxes-pool")
}

func TestCatalogueController(t *testing.T) {
	resources := render(t, "trial", "team")
	deployment := find(t, resources, "Deployment", "trial-controller")
	require.Equal(t, 1, deployment.Spec["replicas"])
	template := deployment.Spec["template"].(map[string]any)
	labels := template["metadata"].(map[string]any)["labels"].(map[string]any)
	require.Equal(t, "briquettes-controller", labels["app.kubernetes.io/name"])
	pod := template["spec"].(map[string]any)
	require.Equal(t, "trial-controller", pod["serviceAccountName"])
	containers := pod["containers"].([]any)
	require.Len(t, containers, 1)
	require.Equal(t, "controller", containers[0].(map[string]any)["name"])
	require.Equal(t, []any{"controller"}, containers[0].(map[string]any)["args"])
	require.Contains(t, containers[0].(map[string]any)["env"], map[string]any{"name": "KAGENT_URL", "value": "http://kagent-controller.kagent.svc:8083"})
	find(t, resources, "RoleBinding", "trial-controller")
	role := find(t, resources, "Role", "trial-controller")
	require.Equal(t, []string{"agents", "harnesses", "agenttemplates", "modelconfigs", "egresspolicies"}, role.Rules[0].Resources)
	require.Equal(t, []string{"list", "watch"}, role.Rules[0].Verbs)
	require.Equal(t, []string{"configmaps"}, role.Rules[1].Resources)
	require.Equal(t, []string{"list", "watch"}, role.Rules[1].Verbs)
}
