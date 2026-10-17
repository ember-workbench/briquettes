package definition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseApprovedExample(t *testing.T) {
	data, err := os.ReadFile("../../config/workflows/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.SchemaVersion != 1 || len(d.Steps) != 5 || d.Steps[3].Operation != "github.ci.inspect" || d.Steps[3].Worker != "github" {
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
	valid := "schema_version: 1\nname: tiny\nstart: a\noutcomes: [done]\ndefaults: {on_limit: 'end:done'}\nsteps:\n- id: a\n  operation: agent.run\n  worker: writer\n  persona: writer\n  with: {}\n  routes: {completed: 'end:done'}\n"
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
	for _, dir := range []string{"workflows", "workers", "personas"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	data := []byte("schema_version: 1\nname: tiny\nstart: a\noutcomes: [done]\ndefaults: {on_limit: 'end:done'}\nsteps:\n- id: a\n  operation: github.ci.inspect\n  worker: github\n  routes: {passed: 'end:done', failed: 'end:done', pending: 'end:done'}\n")
	for _, n := range []string{"one.yaml", "two.yaml"} {
		if err := os.WriteFile(filepath.Join(root, "workflows", n), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Load(filepath.Join(root, "workflows"), filepath.Join(root, "workers"), filepath.Join(root, "personas")); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("want duplicate error, got %v", err)
	}
}

func TestCatalogAcceptsContainedProjectedFiles(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"workflows", "workers", "personas"} {
		os.MkdirAll(filepath.Join(root, dir, "..version"), 0700)
		if err := os.Symlink("..version", filepath.Join(root, dir, "..data")); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"workflows/flow.yaml": "schema_version: 1\nname: triage\nstart: report\noutcomes: [reported]\ndefaults: {on_limit: 'end:reported'}\ninputs: {task: {type: string, required: true}}\nsteps:\n- id: report\n  operation: agent.run\n  worker: coder\n  persona: coder\n  with: {result_contract: {value: report}, instructions: {value: Investigate}, task: {from: inputs.task}}\n  routes: {completed: 'end:reported'}\n",
		"workers/coder.yaml":  "id: coder\nqueue: coder\nrevision: '1'\nworkspace_owner: coder\npersonas: [coder]\noperations: [agent.run]\n",
		"personas/coder.yaml": "id: coder\nrevision: '1'\ninstructions_file: coder.md\nresult_contracts: [report]\n",
		"personas/coder.md":   "Investigate carefully.",
	}
	for name, text := range files {
		dir, file := filepath.Dir(name), filepath.Base(name)
		os.WriteFile(filepath.Join(root, dir, "..version", file), []byte(text), 0600)
		if err := os.Symlink(filepath.Join("..data", file), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load(filepath.Join(root, "workflows"), filepath.Join(root, "workers"), filepath.Join(root, "personas"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resolve("job", "triage", map[string]string{"task": "inspect"}); err != nil {
		t.Fatal(err)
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
	catalog, err := Load("../../config/workflows", "../../config/workers", "../../config/personas")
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

func TestDuplicateWorkerCapabilities(t *testing.T) {
	_, err := parseWorker([]byte("id: coder\nrevision: v1\nqueue: coder\noperations: [git.push, git.push]\n"))
	if err == nil {
		t.Fatal("duplicate capabilities could register an activity twice")
	}
}
