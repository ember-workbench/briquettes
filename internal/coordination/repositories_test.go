package coordination

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestListRepositories(t *testing.T) {
	t.Parallel()
	s := &Service{Config: &config.Config{
		Repositories: map[string]config.RepositoryConfig{
			"zebra": {URL: "https://github.com/example/z.git", Sandbox: &config.SandboxTemplateRef{Namespace: "private", Template: "private-template"}},
			"Alpha": {URL: "https://github.com/example/a.git"},
			"alpha": {URL: "https://github.com/example/another.git"},
		},
		Experts: map[experts.Role]config.AgentRef{experts.Implement: {Namespace: "private", Name: "private-agent"}},
	}}
	// No client, remote, work item or sandbox is required.
	list, err := s.ListRepositories(t.Context())
	require.NoError(t, err)
	body, err := json.Marshal(list)
	require.NoError(t, err)
	require.JSONEq(t, `[{"name":"Alpha","url":"https://github.com/example/a.git"},{"name":"alpha","url":"https://github.com/example/another.git"},{"name":"zebra","url":"https://github.com/example/z.git"}]`, string(body))

	// Returned values cannot mutate the configuration used by creation.
	list[0].URL = "https://example.com/changed.git"
	item, err := s.Config.Resolve(workitems.Creation{Title: "Title", Description: "Details", Repository: "Alpha"})
	require.NoError(t, err)
	require.Equal(t, "https://github.com/example/a.git", item.Repository.URL)
	require.Equal(t, "main", item.Repository.BaseBranch)
}

func TestListRepositoriesEmpty(t *testing.T) {
	t.Parallel()
	s := &Service{Config: &config.Config{}}
	list, err := s.ListRepositories(t.Context())
	require.NoError(t, err)
	body, err := json.Marshal(list)
	require.NoError(t, err)
	require.Equal(t, "[]", string(body))
}
