package executions

import "github.com/ember-workbench/briquettes/internal/workflows/steps"

// ResolveActivity uses the registered owner's phase mapping, without knowing
// any concrete step or activity names. Unknown activities remain observations.
func ResolveActivity(snapshot Snapshot, actual steps.Invocation, name string, registry *steps.Registry) (steps.Invocation, steps.Phase, bool) {
	for _, configured := range snapshot.Definition.Steps {
		descriptor, err := registry.Resolve(configured.Operation, configured.With)
		if err != nil {
			continue
		}
		logical := actual
		logical.StepID = configured.ID
		logical.WorkerID = configured.Worker
		for _, phase := range descriptor.Phases {
			if phase.Activity == name && phase.Matches(logical, actual) {
				return logical, phase, true
			}
		}
	}
	return actual, steps.Phase{}, false
}
