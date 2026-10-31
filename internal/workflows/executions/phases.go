package executions

import "github.com/ember-workbench/briquettes/internal/workflows/steps"

// ResolveActivity uses the registered owner's phase mapping, without knowing
// any concrete step or activity names. Unknown activities remain observations.
func ResolveActivity(snapshot Snapshot, actual steps.Invocation, name string, registry *steps.Registry) (steps.Invocation, steps.Phase, bool) {
	for _, configured := range snapshot.Definition.Steps {
		descriptor, err := registry.Resolve(configured.Type)
		if err != nil {
			continue
		}
		if configured.ID != actual.StepID || configured.Worker != actual.WorkerID {
			continue
		}
		for _, phase := range descriptor.Phases {
			if phase.Activity == name {
				return actual, phase, true
			}
		}
	}
	return actual, steps.Phase{}, false
}
