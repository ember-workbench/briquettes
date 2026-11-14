package config

import (
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

const exampleConfig = `repositories:
  demo:
    url: https://github.com/example/demo.git
foreman:
  namespace: briquettes
  name: foreman
agents:
  researcher:
    namespace: briquettes
    name: researcher
`

func TestResolveFreezesRepositoryBinding(t *testing.T) {
	cfg, err := Load(strings.NewReader(exampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	item, err := cfg.Resolve(workitems.Submission{Title: "Summarize", Description: "Describe the change.", Repository: "demo"})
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
	if _, err := cfg.Resolve(workitems.Submission{Title: "Task", Description: "Description", Repository: "missing"}); err == nil {
		t.Fatal("unknown repository accepted")
	}
}

func TestLoadRejectsLegacyOrInvalidConfiguration(t *testing.T) {
	for _, source := range []string{exampleConfig + "workers: {}\n", strings.Replace(exampleConfig, "https://github.com/example/demo.git", "file:///tmp/repo", 1), strings.Replace(exampleConfig, "name: foreman", "name: ''", 1)} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Error("invalid configuration accepted")
		}
	}
}
