package coordination

import (
	"cmp"
	"context"
	"slices"

	"github.com/ember-workbench/briquettes/internal/repositories"
)

// ListRepositories returns names and URLs from the same loaded configuration
// used for creation, sorted by name. It returns a non-nil slice of independent
// values and performs no external I/O or work-item lookup.
func (s *Service) ListRepositories(_ context.Context) ([]repositories.Repository, error) {
	result := make([]repositories.Repository, 0, len(s.Config.Repositories))
	for name, repository := range s.Config.Repositories {
		result = append(result, repositories.Repository{Name: name, URL: repository.URL})
	}
	slices.SortFunc(result, func(a, b repositories.Repository) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}
