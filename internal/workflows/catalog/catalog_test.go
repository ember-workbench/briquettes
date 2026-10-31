package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestCatalogDescriptions(t *testing.T) {
	for _, tc := range []struct {
		name, workflowHelp, inputHelp string
		valid                         bool
	}{
		{"omitted", "", "", true},
		{"multiline Unicode and markup", "Choose this workflow.\n第二行 <script>", "Supply context.\n<tag>", true},
		{"workflow boundary", strings.Repeat("界", 4096), "", true},
		{"input boundary", "", strings.Repeat("界", 4096), true},
		{"workflow too long", strings.Repeat("a", 4097), "", false},
		{"input too long", "", strings.Repeat("a", 4097), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := workflowFixture(t)
			// Replace fixture metadata so the omitted case also exercises old templates.
			text = strings.ReplaceAll(text, "description: Implement and review a repository change.\n", "")
			text = strings.ReplaceAll(text, "    description: Summarize the desired change.\n", "")
			if tc.workflowHelp != "" {
				text += "\ndescription: " + strconv.Quote(tc.workflowHelp) + "\n"
			}
			if tc.inputHelp != "" {
				text = strings.Replace(text, "  task_title:\n", "  task_title:\n    description: "+strconv.Quote(tc.inputHelp)+"\n", 1)
			}
			c, err := loadTestCatalog(t, catalogFixture(t), text)
			if !tc.valid {
				if err == nil || !strings.Contains(err.Error(), "description exceeds 4096 characters") {
					t.Fatalf("expected description bound error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			d, _ := c.Template("software-change")
			if d.Description != tc.workflowHelp || d.Inputs["task_title"].Description != tc.inputHelp {
				t.Fatal("descriptions lost during catalog loading or copying")
			}
		})
	}
}

func workflowFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../../tests/fixtures/workflows/software-change/workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), "name: software-change\n", "")
	return s
}

func catalogFixture(t *testing.T) string {
	t.Helper()
	return `schema_version: 1
repositories:
  homelab:
    url: https://github.com/example/homelab.git
    base_branch: main
    workflows: {software-change: {template: software-change}}
model_providers:
  gateway: {url: 'https://gateway.example/v1', api_key_env: MODEL_KEY}
harnesses:
  standard:
    type: mock
  inspection:
    type: mock
agents:
  implementer:
    harness: standard
    provider: gateway
    model: coder-model
    reasoning_effort: medium
    instructions: Make focused changes.
  reviewer:
    harness: inspection
    provider: gateway
    model: reviewer-model
    instructions: Explain review findings with evidence.
  reporter:
    harness: standard
    provider: gateway
    model: report-model
workers:
  coder:
    queue: factory-v1-coder
    revision: "1"
    workspace_group: coder
    operations: [agent.implement, agent.review, agent.report, workspace.prepare, git.commit, git.push]
  reviewer:
    queue: factory-v1-reviewer
    revision: "1"
    workspace_group: reviewer
    operations: [agent.implement, agent.review, agent.report, workspace.prepare, git.commit, git.push]
  github:
    queue: factory-v1-github
    revision: "1"
    operations: [github.pr.create, github.ci.inspect]
`
}

func loadTestCatalog(t *testing.T, text string, workflow ...string) (*Catalog, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "factory.yaml")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(path), "workflows")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	content := workflowFixture(t)
	if len(workflow) > 0 {
		content = workflow[0]
	}
	if err := os.WriteFile(filepath.Join(dir, "software-change.yaml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return Load(path, dir, testRegistry(t))
}

func TestLoad(t *testing.T) {
	c, err := loadTestCatalog(t, catalogFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := c.Repository("homelab")
	if !ok || r.ID != "homelab" || r.URL != "https://github.com/example/homelab.git" {
		t.Fatalf("repository: %+v", r)
	}
	d, ok := c.Template("software-change")
	if !ok || d.Name != "software-change" || len(d.Steps) != 8 {
		t.Fatalf("workflow: %+v", d)
	}
	r.Workflows["software-change"] = RepositoryWorkflow{Template: "changed"}
	d.Steps[1].With["instructions"] = stepcontract.Binding{Value: json.RawMessage(`"changed"`)}
	r, _ = c.Repository("homelab")
	d, _ = c.Template("software-change")
	if r.Workflows["software-change"].Template != "software-change" || string(d.Steps[1].With["instructions"].Value) != `"Implement the task."` {
		t.Fatal("catalog can be mutated through lookup results")
	}
}

func TestExampleFactoryAndTemplatesLoad(t *testing.T) {
	_, err := Load("../../../config/factory.yaml", "../../../config/workflow-templates", testRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
}

func TestCatalogRejectsInvalidConfiguration(t *testing.T) {
	valid := catalogFixture(t)
	for name, text := range map[string]string{
		"duplicate": valid + "schema_version: 1\n",
		"unknown":   valid + "extra: true\n",
		"workflow":  strings.Replace(valid, "workflows: {software-change: {template: software-change}}", "workflows: {software-change: {template: missing}}", 1),
		"url":       strings.Replace(valid, "https://github.com/example/homelab.git", "https://other.example/repo", 1),
		"branch":    strings.Replace(valid, "base_branch: main", "base_branch: 'bad branch'", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadTestCatalog(t, text); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
}

func TestLoadCatalogMountedFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "..revision"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "..revision", "factory.yaml"), []byte(catalogFixture(t)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..revision", filepath.Join(root, "..data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..data/factory.yaml", filepath.Join(root, "factory.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "..revision", "software-change.yaml"), []byte(workflowFixture(t)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..data/software-change.yaml", filepath.Join(root, "software-change.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(root, "factory.yaml"), root, testRegistry(t)); err != nil {
		t.Fatal(err)
	}
	if workers, err := LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t)); err != nil || workers["coder"].ID != "coder" {
		t.Fatalf("workers: %v %v", workers, err)
	}
}

func TestCatalogRejectsInvalidWorkflows(t *testing.T) {
	valid := workflowFixture(t)
	for name, content := range map[string]string{
		"worker":            strings.ReplaceAll(valid, "worker: coder", "worker: missing"),
		"zero-policy":       strings.Replace(valid, "attempts: 2", "attempts: 0", 1),
		"name":              "name: software-change\n" + valid,
		"instruction-files": strings.Replace(valid, "instructions: {value: Implement the task.}", "instruction_files: {value: [IMPLEMENT.md]}", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadTestCatalog(t, catalogFixture(t), content); err == nil {
				t.Fatal("accepted invalid workflow")
			}
		})
	}
}

func TestCatalogResolveSubmission(t *testing.T) {
	c, err := loadTestCatalog(t, catalogFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]string{"task_title": "fix", "working_branch": "fix/task"}
	e, err := c.ResolveSubmission("job", "homelab", "software-change", input)
	if err != nil {
		t.Fatal(err)
	}
	if e.RepositoryID != "homelab" || e.Inputs["repository"] != "https://github.com/example/homelab.git" || e.Inputs["base_branch"] != "main" || e.Source.ConfigDigest == "" {
		t.Fatalf("snapshot: %+v", e)
	}
	if _, ok := input["repository"]; ok {
		t.Fatal("mutated caller inputs")
	}
	input["task_description"] = "First line\n第二行"
	detailed, err := c.ResolveSubmission("detailed", "homelab", "software-change", input)
	if err != nil {
		t.Fatal(err)
	}
	if detailed.Inputs["task_title"] != "fix" || detailed.Inputs["task_description"] != "First line\n第二行" {
		t.Fatalf("lost task details: %+v", detailed.Inputs)
	}
	for _, values := range []map[string]string{
		{"task_title": "fix", "working_branch": "fix/task", "repository": "https://github.com/other/repo.git"},
		{"task_title": "fix", "working_branch": "fix/task", "base_branch": "other"},
		{"task_title": "fix", "working_branch": "bad branch"},
		{"task_title": "fix", "working_branch": "fix/task", "unknown": "value"},
		{"working_branch": "fix/task"},
		{"task_title": " ", "working_branch": "fix/task"},
		{"task": "legacy", "working_branch": "fix/task"},
	} {
		if _, err := c.ResolveSubmission("job", "homelab", "software-change", values); err == nil {
			t.Fatalf("accepted invalid inputs: %v", values)
		}
	}
}

func TestNamedWorkflowsResolveDistinctInstructions(t *testing.T) {
	config := strings.Replace(catalogFixture(t), "workflows: {software-change: {template: software-change}}", `workflows:
      maintenance:
        template: software-change
        instructions:
          implement: Maintain this repository.
      new-feature:
        template: software-change
        instructions:
          implement: Build the requested feature.`, 1)
	c, err := loadTestCatalog(t, config)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"maintenance": "Maintain this repository.", "new-feature": "Build the requested feature."} {
		e, err := c.ResolveSubmission("job-"+name, "homelab", name, map[string]string{"task_title": "work", "working_branch": "feat/work"})
		if err != nil {
			t.Fatal(err)
		}
		if e.Request.Workflow != name || e.Definition.Name != "software-change" {
			t.Fatalf("identities: %+v", e)
		}
		var actual string
		if err := json.Unmarshal(e.Definition.Steps[1].With["instructions"].Value, &actual); err != nil {
			t.Fatal(err)
		}
		if actual != want {
			t.Fatalf("%s instructions: %q", name, actual)
		}
		if string(e.Definition.Steps[7].With["instructions"].Value) != `"Review the task."` {
			t.Fatal("lost default review guidance")
		}
	}
	d, _ := c.Template("software-change")
	if string(d.Steps[1].With["instructions"].Value) != `"Implement the task."` {
		t.Fatal("mutated shared template")
	}
	for _, step := range []string{"missing", "pull-request"} {
		bad := strings.Replace(config, "          implement: Maintain", "          "+step+": Maintain", 1)
		if _, err := loadTestCatalog(t, bad); err == nil {
			t.Fatalf("accepted override on %s", step)
		}
	}
}
