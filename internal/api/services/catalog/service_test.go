package catalog

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

type memoryCatalog struct {
	repositories []workflowcatalog.RepositoryConfig
	templates    map[string]definition.Definition
}

func (c *memoryCatalog) Repositories() []workflowcatalog.RepositoryConfig { return c.repositories }
func (c *memoryCatalog) Repository(id string) (workflowcatalog.RepositoryConfig, bool) {
	for _, r := range c.repositories {
		if r.ID == id {
			return r, true
		}
	}
	return workflowcatalog.RepositoryConfig{}, false
}
func (c *memoryCatalog) Template(id string) (definition.Definition, bool) {
	d, ok := c.templates[id]
	return d, ok
}

func TestCatalogPaginationIncludesEmptyRepositories(t *testing.T) {
	reader := &memoryCatalog{repositories: []workflowcatalog.RepositoryConfig{
		{ID: "z", URL: "https://github.com/a/z", Workflows: map[string]workflowcatalog.RepositoryWorkflow{}},
		{ID: "b", URL: "https://github.com/a/b", Workflows: map[string]workflowcatalog.RepositoryWorkflow{"later": {}, "first": {}}},
		{ID: "a", URL: "https://github.com/a/a"},
	}}
	service := New(reader)
	first, err := service.Repositories(context.Background(), Filter{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []Repository{{ID: "a", URL: "https://github.com/a/a", Workflows: []string{}}, {ID: "b", URL: "https://github.com/a/b", Workflows: []string{"first", "later"}}}, first.Items)
	require.Equal(t, "b", first.NextCursor)
	last, err := service.Repositories(context.Background(), Filter{After: first.NextCursor, Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []Repository{{ID: "z", URL: "https://github.com/a/z", Workflows: []string{}}}, last.Items)
	require.Empty(t, last.NextCursor)
	all, err := service.Repositories(context.Background(), Filter{})
	require.NoError(t, err)
	require.Len(t, all.Items, 3)
	require.Equal(t, "z", reader.repositories[0].ID, "listing must not mutate its catalog")
}

func TestWorkflowListingHidesInjectedInputs(t *testing.T) {
	defaultTitle := "maintenance"
	reader := &memoryCatalog{repositories: []workflowcatalog.RepositoryConfig{{ID: "project", Workflows: map[string]workflowcatalog.RepositoryWorkflow{"z": {Template: "change"}, "a": {Template: "change"}}}}, templates: map[string]definition.Definition{"change": {Description: "Change work", Inputs: map[string]definition.InputDeclaration{"repository": {Type: "repository_url"}, "base_branch": {Type: "git_branch"}, "task_title": {Type: "string", Default: &defaultTitle}}}}}
	list, err := New(reader).Workflows(context.Background(), "project")
	require.NoError(t, err)
	require.Equal(t, "a", list[0].ID)
	require.Equal(t, "z", list[1].ID)
	require.Equal(t, "Change work", list[0].Description)
	require.NotContains(t, list[0].Inputs, "repository")
	require.NotContains(t, list[0].Inputs, "base_branch")
	require.Equal(t, "maintenance", *list[0].Inputs["task_title"].Default)
	*list[0].Inputs["task_title"].Default = "edited"
	require.Equal(t, "maintenance", defaultTitle, "response values must be detached")
	_, err = New(reader).Workflows(context.Background(), "missing")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestCatalogPreservesCancellationAndRejectsInvalidLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := New(&memoryCatalog{})
	_, err := service.Repositories(ctx, Filter{})
	require.ErrorIs(t, err, context.Canceled)
	_, err = service.Workflows(ctx, "project")
	require.ErrorIs(t, err, context.Canceled)
	for _, limit := range []int{-1, 501} {
		_, err = service.Repositories(context.Background(), Filter{Limit: limit})
		require.ErrorIs(t, err, ErrInvalid)
	}
	_, err = New(nil).Repositories(context.Background(), Filter{})
	require.ErrorIs(t, err, ErrUnavailable)
}
