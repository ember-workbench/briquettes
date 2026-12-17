package coordination

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
)

var expertDescriptions = map[experts.Role]string{
	experts.Spec:      "Spec clarifies requirements and develops specifications. Include the goal, open decisions, and relevant repository context.",
	experts.Implement: "Implement makes and verifies repository changes in a prepared sandbox. Include the requested behavior, constraints, and verification expectations.",
	experts.Review:    "Review independently assesses changes or proposals and reports findings. Include the requirements, change or proposal reference, and verification evidence.",
	experts.Platform:  "Platform investigates infrastructure and observability questions. Include the environment, symptoms, time range, and known evidence.",
}

// ListExperts returns the deployment's configured delegation targets in role
// order. It performs no work-item lookup or external I/O.
func (s *Service) ListExperts(_ context.Context) ([]experts.Expert, error) {
	roles := experts.Roles()
	result := make([]experts.Expert, 0, len(roles))
	for _, role := range roles {
		if binding, ok := s.Config.Experts[role]; ok {
			result = append(result, experts.Expert{ID: binding.Name, Description: expertDescriptions[role]})
		}
	}
	return result, nil
}

func resolveExpert(bindings map[experts.Role]config.AgentRef, id string) (experts.Role, bool) {
	var match experts.Role
	for _, role := range experts.Roles() {
		if binding, ok := bindings[role]; ok && binding.Name == id {
			if match != "" {
				return "", false
			}
			match = role
		}
	}
	return match, match != ""
}
