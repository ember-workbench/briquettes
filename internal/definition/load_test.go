package definition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseApprovedExample(t *testing.T) {
	data, err := os.ReadFile("../../docs/superpowers/specs/examples/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.SchemaVersion != 1 || len(d.Steps) != 6 || d.Steps[4].Operation != "github.ci.inspect" || d.Steps[4].Worker != "github" {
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
