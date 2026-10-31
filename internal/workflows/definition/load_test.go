package definition

import (
	"os"
	"strings"
	"testing"
)

func TestParseApprovedExample(t *testing.T) {
	data, err := os.ReadFile("../../../tests/fixtures/workflows/software-change/workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.SchemaVersion != 1 || len(d.Steps) != 8 || d.Steps[5].Type != "github.ci.inspect" || d.Steps[5].Worker != "github" {
		t.Fatalf("wrong definition: %+v", d)
	}
	agents := 0
	for _, s := range d.Steps {
		if s.Type == "agent.implement" || s.Type == "agent.review" {
			agents++
		}
	}
	if agents != 2 {
		t.Fatalf("agent steps = %d", agents)
	}
}

func TestRejectAmbiguousYAML(t *testing.T) {
	valid := "schema_version: 1\nname: tiny\nstart: a\noutcomes: [done]\ndefaults: {on_limit: 'end:done'}\nsteps:\n- id: a\n  type: agent.implement\n  worker: writer\n  with: {}\n  routes: {completed: 'end:done'}\n"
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

func TestRejectExplicitZeroPolicy(t *testing.T) {
	data, err := os.ReadFile("../../../tests/fixtures/workflows/software-change/workflow.yaml")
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

func TestRejectExplicitNullPolicy(t *testing.T) {
	for _, field := range []string{"attempts", "max_visits", "timeout", "schedule_timeout"} {
		for name, text := range map[string]string{
			"defaults": "defaults: {" + field + ": null}",
			"step":     "steps: [{id: example, " + field + ": null}]",
		} {
			t.Run(name+"/"+field, func(t *testing.T) {
				var definition Definition
				if err := DecodeYAML([]byte(text), &definition); err == nil {
					t.Fatalf("accepted explicit null %s policy", field)
				}
			})
		}
	}
	var definition Definition
	if err := DecodeYAML([]byte("defaults: {}\nsteps: [{id: example}]"), &definition); err != nil {
		t.Fatalf("omitted policies must remain valid: %v", err)
	}
}
