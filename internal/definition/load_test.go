package definition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reportWorkflow = `schema_version: 1
name: report
start: report
outcomes: [done]
workers:
  investigator: {queue: investigate, revision: '1', workspace_owner: investigation-files}
defaults: {on_limit: 'end:done'}
steps:
- id: report
  operation: agent.run
  worker: investigator
  with: {result_contract: {value: report}, task: {value: Investigate}}
  routes: {completed: 'end:done'}
`

func TestWorkflowOwnsWorkerConfiguration(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "report.yaml"), []byte(reportWorkflow), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	e, err := catalog.Resolve("job", "report", nil)
	if err != nil {
		t.Fatal(err)
	}
	w := e.Workers["investigator"]
	if w.Queue != "investigate" || w.WorkspaceOwner != "investigation-files" || len(w.Operations) != 1 || w.Operations[0] != "agent.run" {
		t.Fatal(w)
	}
}

func TestParseApprovedExample(t *testing.T) {
	data, err := os.ReadFile("../../config/workflows/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.SchemaVersion != 1 || len(d.Steps) != 7 || d.Steps[4].Operation != "github.ci.inspect" || d.Steps[4].Worker != "github" {
		t.Fatalf("wrong definition: %+v", d)
	}
	agents := 0
	for _, s := range d.Steps {
		if s.Operation == "agent.run" {
			agents++
		}
	}
	if agents != 2 {
		t.Fatalf("agent steps = %d", agents)
	}
}

func TestRejectAmbiguousYAML(t *testing.T) {
	valid := "schema_version: 1\nname: tiny\nstart: a\noutcomes: [done]\ndefaults: {on_limit: 'end:done'}\nsteps:\n- id: a\n  operation: agent.run\n  worker: writer\n  with: {}\n  routes: {completed: 'end:done'}\n"
	for name, data := range map[string]string{
		"duplicate": valid + "name: other\n",
		"alias":     valid + "inputs: &x {}\nextra: *x\n",
		"anchor":    valid + "inputs: &x {}\n",
		"documents": valid + "---\nname: other\n",
		"unknown":   valid + "typo: true\n",
		"oversize":  strings.Repeat(" ", 256*1024+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(data)); err == nil {
				t.Fatal("accepted ambiguous definition")
			}
		})
	}
}

func TestCatalogRejectsDuplicateNames(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"one.yaml", "two.yaml"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(reportWorkflow), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("want duplicate error, got %v", err)
	}
}

func TestCatalogAcceptsContainedProjectedFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "..version"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "..version", "flow.yaml"), []byte(reportWorkflow), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..version", filepath.Join(root, "..data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..data/flow.yaml", filepath.Join(root, "flow.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogRejectsEscapingProjectedFiles(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "flow.yaml")
	if err := os.WriteFile(outside, []byte(reportWorkflow), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "flow.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("accepted workflow outside catalog")
	}
}

func TestRejectExplicitZeroPolicy(t *testing.T) {
	data, err := os.ReadFile("../../config/workflows/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"attempts", "max_visits"} {
		text := strings.Replace(string(data), field+": "+map[string]string{"attempts": "2", "max_visits": "1"}[field], field+": 0", 1)
		if _, err := Parse([]byte(text)); err == nil {
			t.Fatal("zero policy accepted", field)
		}
	}
}

func TestDeploymentCatalog(t *testing.T) {
	catalog, err := Load("../../config/workflows")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"software-change", "platform-triage"} {
		inputs := map[string]string{"task": "Investigate or implement"}
		if name == "software-change" {
			inputs["repository"] = "https://github.com/example/project.git"
			inputs["base_branch"] = "main"
		}
		if _, err := catalog.Resolve("fixture", name, inputs); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkerDeclarationsAreValidated(t *testing.T) {
	for name, text := range map[string]string{
		"missing":   strings.Replace(reportWorkflow, "worker: investigator", "worker: missing", 1),
		"owner":     strings.Replace(reportWorkflow, "workspace_owner: investigation-files", "workspace_owner: ../escape", 1),
		"no_owner":  strings.Replace(reportWorkflow, ", workspace_owner: investigation-files", "", 1),
		"queue":     strings.Replace(reportWorkflow, "queue: investigate", "queue: ''", 1),
		"operation": strings.Replace(reportWorkflow, "operation: agent.run", "operation: unknown", 1),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "flow.yaml"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(root); err == nil {
				t.Fatal("accepted invalid worker")
			}
		})
	}
}

func TestSharedWorkerDeclarationsMustAgree(t *testing.T) {
	for _, field := range []string{"queue: investigate", "revision: '1'", "workspace_owner: investigation-files"} {
		t.Run(field, func(t *testing.T) {
			root := t.TempDir()
			first := reportWorkflow
			second := strings.Replace(first, "name: report", "name: other", 1)
			second = strings.Replace(second, field, strings.Split(field, ":")[0]+": changed", 1)
			for name, text := range map[string]string{"a.yaml": first, "b.yaml": second} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "conflicting") {
				t.Fatalf("want conflict, got %v", err)
			}
		})
	}
}

func TestSharedWorkerUnionsOperationsWithoutExpandingExecutionSnapshot(t *testing.T) {
	root := t.TempDir()
	first := reportWorkflow
	second := strings.Replace(first, "name: report", "name: commit", 1)
	second = strings.Replace(second, "operation: agent.run", "operation: git.commit", 1)
	second = strings.Replace(second, "with: {result_contract: {value: report}, task: {value: Investigate}}", "with: {commit_message: {value: test}}", 1)
	for name, text := range map[string]string{"a.yaml": first, "b.yaml": second} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := c.Worker("investigator")
	if !ok || len(w.Operations) != 2 {
		t.Fatal(w)
	}
	w.Operations[0] = "mutated"
	e, err := c.Resolve("job", "report", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Workers["investigator"].Operations; len(got) != 1 || got[0] != "agent.run" {
		t.Fatal(got)
	}
	w, _ = c.Worker("investigator")
	if w.Operations[0] == "mutated" {
		t.Fatal("worker accessor exposed catalog storage")
	}
}
