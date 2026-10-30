package definition

import (
	"fmt"
	"maps"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func validateBindings(d Definition, registry *steps.Registry) error {
	specs := map[string]steps.Contract{}
	pred := map[string][]string{}
	for _, s := range d.Steps {
		descriptor, _ := registry.Resolve(s.Operation, s.With)
		c := descriptor.Contract
		specs[s.ID] = c
		for _, target := range s.Routes {
			if !strings.HasPrefix(target, TerminalRoutePrefix) {
				pred[target] = append(pred[target], s.ID)
			}
		}
	}
	reachable := map[string]bool{}
	visit := []string{d.Start}
	for len(visit) > 0 {
		id := visit[0]
		visit = visit[1:]
		if reachable[id] {
			continue
		}
		reachable[id] = true
		for _, s := range d.Steps {
			if s.ID == id {
				for _, to := range s.Routes {
					if !strings.HasPrefix(to, TerminalRoutePrefix) {
						visit = append(visit, to)
					}
				}
			}
		}
	}
	for _, s := range d.Steps {
		if !reachable[s.ID] {
			return fmt.Errorf("unreachable step %s", s.ID)
		}
	}
	// Dominators describe outputs guaranteed on the FIRST entry as well as later
	// loop entries. A backwards edge cannot manufacture a first-visit dependency.
	dom := map[string]map[string]bool{}
	for id := range reachable {
		dom[id] = maps.Clone(reachable)
	}
	dom[d.Start] = map[string]bool{d.Start: true}
	changed := true
	for changed {
		changed = false
		for _, s := range d.Steps {
			if s.ID == d.Start {
				continue
			}
			next := maps.Clone(reachable)
			for _, p := range pred[s.ID] {
				for k := range next {
					if !dom[p][k] {
						delete(next, k)
					}
				}
			}
			next[s.ID] = true
			if !maps.Equal(next, dom[s.ID]) {
				dom[s.ID] = next
				changed = true
			}
		}
	}
	for _, s := range d.Steps {
		for name, b := range s.With {
			if b.From == "" {
				continue
			}
			field := specs[s.ID].Inputs[name]
			fallback := len(b.Default) > 0 || field.Optional
			parts := strings.Split(b.From, ".")
			var kind string
			available := true
			switch {
			case len(parts) == 2 && parts[0] == steps.ReferenceRequest:
				switch parts[1] {
				case steps.FieldWorkflow:
					kind = steps.ValueKindString
				default:
					return fmt.Errorf("unknown reference %s", b.From)
				}
			case len(parts) == 2 && parts[0] == steps.ReferenceInputs:
				input, ok := d.Inputs[parts[1]]
				if !ok {
					return fmt.Errorf("unknown reference %s", b.From)
				}
				kind = steps.ValueKindString
				available = input.Required || input.Default != nil
			case len(parts) == 3 && parts[0] == steps.ReferenceSteps:
				source, ok := specs[parts[1]]
				if !ok {
					return fmt.Errorf("unknown step reference %s", b.From)
				}
				kind = typeName(source.Outputs[parts[2]])
				available = dom[s.ID][parts[1]] && s.ID != parts[1]
			case len(parts) == 2 && parts[0] == steps.ReferenceIncoming:
				available = s.ID != d.Start
				for _, p := range pred[s.ID] {
					k := typeName(specs[p].Outputs[parts[1]])
					if k == "" {
						available = false
						continue
					}
					if kind != "" && kind != k {
						return fmt.Errorf("incompatible incoming field %s", b.From)
					}
					kind = k
				}
			default:
				return fmt.Errorf("invalid reference %s", b.From)
			}
			if kind == "" {
				return fmt.Errorf("unknown exported field %s", b.From)
			}
			if kind != field.Type.Name() {
				return fmt.Errorf("reference %s has type %s, expected %s", b.From, kind, field.Type.Name())
			}
			if !available && !fallback {
				return fmt.Errorf("reference %s is not available on every path to %s", b.From, s.ID)
			}
		}
	}
	return nil
}

func typeName(t steps.ValueType) string {
	if t == nil {
		return ""
	}
	return t.Name()
}
