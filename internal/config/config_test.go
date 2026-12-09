package config

import (
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

const exampleConfig = `foreman:
  namespace: briquettes
  name: foreman
repositories:
  demo:
    url: https://github.com/example/demo.git
experts:
  spec:
    namespace: briquettes
    name: spec
  implement:
    namespace: briquettes
    name: implement
  review:
    namespace: briquettes
    name: review
  platform:
    namespace: briquettes
    name: platform
`

func TestResolveFreezesRepositoryBinding(t *testing.T) {
	cfg, err := Load(strings.NewReader(exampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	item, err := cfg.Resolve(workitems.Creation{Title: "Summarize", Description: "Describe the change.", Repository: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Repositories["demo"] = RepositoryConfig{URL: "https://github.com/example/other.git"}
	if item.Repository.Name != "demo" || item.Repository.URL != "https://github.com/example/demo.git" || item.Repository.BaseBranch != "main" {
		t.Fatalf("binding changed: %+v", item.Repository)
	}
}

func TestResolveRejectsUnknownRepository(t *testing.T) {
	cfg, err := Load(strings.NewReader(exampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Resolve(workitems.Creation{Title: "Task", Description: "Description", Repository: "missing"}); err == nil {
		t.Fatal("unknown repository accepted")
	}
}

func TestLoadRejectsLegacyOrInvalidConfiguration(t *testing.T) {
	for _, source := range []string{exampleConfig + "workers: {}\n", strings.Replace(exampleConfig, "https://github.com/example/demo.git", "file:///tmp/repo", 1), strings.Replace(exampleConfig, "name: spec", "name: ''", 1)} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Error("invalid configuration accepted")
		}
	}
}

func TestLoadRequiresEveryExpertBinding(t *testing.T) {
	if _, err := Load(strings.NewReader(exampleConfig)); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"spec", "implement", "review", "platform"} {
		t.Run(role, func(t *testing.T) {
			block := "  " + role + ":\n    namespace: briquettes\n    name: " + role + "\n"
			for _, source := range []string{
				strings.Replace(exampleConfig, block, "", 1),
				strings.Replace(exampleConfig, block, strings.Replace(block, "name: "+role, "name: ''", 1), 1),
			} {
				if _, err := Load(strings.NewReader(source)); err == nil {
					t.Fatal("invalid expert binding accepted")
				}
			}
		})
	}
	for _, source := range []string{
		exampleConfig + "  unknown:\n    namespace: briquettes\n    name: unknown\n",
		"repositories:\n  demo:\n    url: https://github.com/example/demo.git\nspec:\n  namespace: briquettes\n  name: spec\n",
	} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Fatal("unsupported expert configuration accepted")
		}
	}
}

func TestLoadValidatesExpertResourceNames(t *testing.T) {
	const binding = "  spec:\n    namespace: briquettes\n    name: spec\n"
	for _, row := range []struct {
		namespace, name string
		valid           bool
	}{
		{"bad_namespace", "spec", false},
		{"Bad-Namespace", "spec", false},
		{"namespace-", "spec", false},
		{"space.name", "spec", false},
		{strings.Repeat("n", 64), "spec", false},
		{"briquettes", "Bad-Agent", false},
		{"briquettes", "bad_agent", false},
		{"briquettes", "agent-", false},
		{"briquettes", "agent..name", false},
		{"briquettes", strings.Repeat("a", 254), false},
		{strings.Repeat("n", 63), "spec.v2", true},
		{"briquettes", strings.Repeat("a", 253), true},
	} {
		t.Run(row.namespace+"/"+row.name, func(t *testing.T) {
			replacement := "  spec:\n    namespace: " + row.namespace + "\n    name: " + row.name + "\n"
			_, err := Load(strings.NewReader(strings.Replace(exampleConfig, binding, replacement, 1)))
			if row.valid && err != nil {
				t.Fatal(err)
			}
			if !row.valid && err == nil {
				t.Fatal("malformed resource binding accepted")
			}
		})
	}
}

func TestLoadRepositorySandboxBinding(t *testing.T) {
	valid := strings.Replace(exampleConfig, "    url: https://github.com/example/demo.git", "    url: https://github.com/example/demo.git\n    sandbox:\n      namespace: briquettes\n      template: markdown", 1)
	if _, err := Load(strings.NewReader(valid)); err != nil {
		t.Fatalf("valid sandbox binding rejected: %v", err)
	}
	for _, source := range []string{
		strings.Replace(valid, "      namespace: briquettes\n", "", 1),
		strings.Replace(valid, "      template: markdown\n", "", 1),
		strings.Replace(valid, "template: markdown", "template: bad_template", 1),
		strings.Replace(valid, "namespace: briquettes", "namespace: Bad", 1),
		strings.Replace(valid, "template: markdown", "unknown: markdown", 1),
	} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Fatalf("invalid sandbox binding accepted: %s", source)
		}
	}
}

func TestLoadRejectsRetiredExpertRoles(t *testing.T) {
	for _, role := range []string{"triage", "researcher"} {
		source := exampleConfig + "  " + role + ":\n    namespace: briquettes\n    name: " + role + "\n"
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Fatalf("retired expert %s accepted", role)
		}
	}
}

func TestLoadValidatesForemanBinding(t *testing.T) {
	for _, binding := range []string{"", "foreman:\n  namespace: Bad\n  name: foreman\n"} {
		source := strings.Replace(exampleConfig, "foreman:\n  namespace: briquettes\n  name: foreman\n", binding, 1)
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Fatal("invalid foreman accepted")
		}
	}
}
