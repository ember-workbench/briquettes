package catalog

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

// Reader supplies validated deployment configuration without execution persistence.
type Reader interface {
	Repository(string) (workflowcatalog.RepositoryConfig, bool)
	Repositories() []workflowcatalog.RepositoryConfig
	Template(string) (definition.Definition, bool)
}

// Service owns catalog listing, ordering, pagination and user-input visibility.
type Service struct{ catalog Reader }

// New binds an already loaded catalog; a nil reader reports ErrUnavailable.
func New(reader Reader) *Service { return &Service{catalog: reader} }

// Repositories returns a detached, sorted page including repositories without executions.
func (s *Service) Repositories(ctx context.Context, filter Filter) (Page, error) {
	page := Page{Items: []Repository{}}
	if err := ctx.Err(); err != nil {
		return page, err
	}
	if s == nil || s.catalog == nil {
		return page, ErrUnavailable
	}
	if filter.Limit == 0 {
		filter.Limit = DefaultPageSize
	}
	if filter.Limit < 1 || filter.Limit > MaxPageSize {
		return page, fmt.Errorf("%w: invalid page limit", ErrInvalid)
	}
	repositories := slices.Clone(s.catalog.Repositories())
	slices.SortFunc(repositories, func(a, b workflowcatalog.RepositoryConfig) int { return cmp.Compare(a.ID, b.ID) })
	for _, r := range repositories {
		if r.ID <= filter.After {
			continue
		}
		if len(page.Items) == filter.Limit {
			page.NextCursor = page.Items[len(page.Items)-1].ID
			break
		}
		names := make([]string, 0, len(r.Workflows))
		for name := range r.Workflows {
			names = append(names, name)
		}
		slices.Sort(names)
		page.Items = append(page.Items, Repository{ID: r.ID, URL: r.URL, BaseBranch: r.BaseBranch, Workflows: names})
	}
	return page, nil
}

// Workflows returns sorted workflows with deployment-injected inputs hidden.
func (s *Service) Workflows(ctx context.Context, repository string) ([]Workflow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.catalog == nil {
		return nil, ErrUnavailable
	}
	configured, ok := s.catalog.Repository(repository)
	if !ok {
		return nil, ErrNotFound
	}
	names := make([]string, 0, len(configured.Workflows))
	for name := range configured.Workflows {
		names = append(names, name)
	}
	slices.Sort(names)
	result := make([]Workflow, 0, len(names))
	for _, name := range names {
		binding := configured.Workflows[name]
		template, _ := s.catalog.Template(binding.Template)
		inputs := workflowcatalog.UserInputs(template)
		for key, input := range inputs {
			if input.Default != nil {
				input.Default = new(*input.Default)
				inputs[key] = input
			}
		}
		result = append(result, Workflow{ID: name, Template: binding.Template, Description: template.Description, Inputs: inputs})
	}
	return result, nil
}
