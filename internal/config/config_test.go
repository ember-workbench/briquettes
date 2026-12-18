package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const exampleConfig = `repositories:
  demo:
    url: https://github.com/example/demo.git
    team: delivery
teams:
  delivery:
    name: Delivery
    foreman: foreman
    experts:
      spec:
        description: Clarify the requirements.
`

func TestLoadRejectsLegacyOrInvalidConfiguration(t *testing.T) {
	for _, source := range []string{exampleConfig + "workers: {}\n", strings.Replace(exampleConfig, "https://github.com/example/demo.git", "file:///tmp/repo", 1), strings.Replace(exampleConfig, "spec:", "spec:\n        agent: spec", 1)} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Error("invalid configuration accepted")
		}
	}
}

func TestLoadRequiresAnExplicitTeamForEveryRepository(t *testing.T) {
	for _, source := range []string{
		strings.Replace(exampleConfig, "    team: delivery\n", "", 1),
		strings.Replace(exampleConfig, "team: delivery", "team: missing", 1),
	} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Fatal("unassigned repository accepted")
		}
	}
}

func TestLoadResolvesEachRepositoryTeam(t *testing.T) {
	source := strings.Replace(exampleConfig, "teams:", `  other:
    url: https://github.com/example/other.git
    team: platform
    sandbox: isolated
teams:
  platform:
    name: Platform
    foreman: platform-foreman`, 1)
	cfg, err := Load(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	delivery, ok := cfg.RepositoryTeam("demo")
	if !ok || delivery.Foreman != "foreman" || delivery.Experts["spec"].Description == "" {
		t.Fatalf("unexpected delivery team: %+v", delivery)
	}
	platform, ok := cfg.RepositoryTeam("other")
	if !ok || platform.Foreman != "platform-foreman" || len(platform.Experts) != 0 {
		t.Fatalf("unexpected platform team: %+v", platform)
	}
	if got := cfg.Repositories["other"].Sandbox; got != "isolated" {
		t.Fatalf("unexpected sandbox template: %+v", got)
	}
}

func TestLoadRejectsInvalidTeamAndTemplateNames(t *testing.T) {
	for _, source := range []string{
		strings.Replace(exampleConfig, "foreman: foreman", "foreman: Bad", 1),
		strings.Replace(exampleConfig, "spec:", "foreman:", 1),
		strings.Replace(exampleConfig, "foreman: foreman", "foreman: other/foreman", 1),
		strings.Replace(exampleConfig, "spec:", "Bad-Agent:", 1),
		strings.Replace(exampleConfig, "spec:", "invalid_agent:", 1),
		strings.Replace(exampleConfig, "Clarify the requirements.", "''", 1),
		strings.Replace(exampleConfig, "    team: delivery", "    team: delivery\n    sandbox: bad_template", 1),
		strings.Replace(exampleConfig, "spec:", "spec:\n        namespace: another", 1),
	} {
		if _, err := Load(strings.NewReader(source)); err == nil {
			t.Errorf("invalid configuration accepted: %s", source)
		}
	}
}

func TestForemanIsSelectedByConfiguration(t *testing.T) {
	source := strings.Replace(exampleConfig, "foreman: foreman", "foreman: lead", 1)
	source = strings.Replace(source, "spec:", "foreman:", 1)
	cfg, err := Load(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	team, ok := cfg.RepositoryTeam("demo")
	if !ok || team.Foreman != "lead" || team.Experts["foreman"].Description == "" {
		t.Fatalf("unexpected team assignment: %+v", team)
	}
}

func TestListRepositories(t *testing.T) {
	t.Parallel()
	cfg := &Config{
		Repositories: map[string]RepositoryConfig{
			"zebra": {URL: "https://github.com/example/z.git", Sandbox: "private-template"},
			"Alpha": {URL: "https://github.com/example/a.git"},
			"alpha": {URL: "https://github.com/example/another.git"},
		},
	}
	// No client, remote, work item or sandbox is required.
	list := cfg.ListRepositories()
	body, err := json.Marshal(list)
	require.NoError(t, err)
	require.JSONEq(t, `[{"name":"Alpha","url":"https://github.com/example/a.git"},{"name":"alpha","url":"https://github.com/example/another.git"},{"name":"zebra","url":"https://github.com/example/z.git"}]`, string(body))

	// Returned values cannot mutate the configuration used by creation.
	list[0].URL = "https://example.com/changed.git"
	require.Equal(t, "https://github.com/example/a.git", cfg.Repositories["Alpha"].URL)
}

func TestListRepositoriesEmpty(t *testing.T) {
	t.Parallel()
	cfg := &Config{}
	list := cfg.ListRepositories()
	body, err := json.Marshal(list)
	require.NoError(t, err)
	require.Equal(t, "[]", string(body))
}

func TestHTTPSOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		"https://EXAMPLE.org:443/":   "https://example.org",
		"https://[2001:db8::1]:8443": "https://[2001:db8::1]:8443",
		"https://[::1]:443":          "https://[::1]",
	} {
		got, err := HTTPSOrigin(raw)
		require.NoError(t, err, raw)
		require.Equal(t, want, got)
	}
	for _, raw := range []string{"http://example.org", "https://user@example.org", "https://example.org/path", "https://example.org?", "https://example.org#", "https://example.org:0", "https://example.org:65536"} {
		_, err := HTTPSOrigin(raw)
		require.Error(t, err, raw)
	}
}
