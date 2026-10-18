package definition

import (
	"fmt"
	"maps"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
)

func validateBindings(d contracts.Definition) error {
	specs := map[string]operations.Contract{}
	pred := map[string][]string{}
	for _, s := range d.Steps {
		c, _ := operations.Describe(s)
		specs[s.ID] = c
		for _, target := range s.Routes {
			if !strings.HasPrefix(target, "end:") {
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
					if !strings.HasPrefix(to, "end:") {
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
		if checkout, ok := s.With["checkout"]; ok && s.Operation == contracts.OperationAgent {
			parts := strings.Split(checkout.From, ".")
			if len(parts) != 3 || parts[0] != contracts.ReferenceSteps || parts[2] != "workspace" || len(checkout.Default) > 0 {
				return fmt.Errorf("step %s: checkout must reference a git.checkout workspace without a fallback", s.ID)
			}
			var source *contracts.Step
			for n := range d.Steps {
				if d.Steps[n].ID == parts[1] {
					source = &d.Steps[n]
				}
			}
			if source == nil || source.Operation != contracts.OperationCheckout || source.Worker != s.Worker {
				return fmt.Errorf("step %s: checkout must run on the same worker", s.ID)
			}
			_, candidateCheckout := source.With["candidate"]
			_, reviewsCandidate := s.With["candidate"]
			if candidateCheckout != reviewsCandidate {
				return fmt.Errorf("step %s: checkout must select the required branch or candidate", s.ID)
			}
		}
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
			case len(parts) == 2 && parts[0] == contracts.ReferenceRequest:
				switch parts[1] {
				case contracts.FieldRepository, contracts.FieldBaseBranch, contracts.FieldWorkflow:
					kind = contracts.InputTypeString
				default:
					return fmt.Errorf("unknown reference %s", b.From)
				}
			case len(parts) == 2 && parts[0] == contracts.ReferenceInputs:
				input, ok := d.Inputs[parts[1]]
				if !ok {
					return fmt.Errorf("unknown reference %s", b.From)
				}
				kind = contracts.InputTypeString
				available = input.Required || input.Default != nil || input.DefaultFrom != ""
			case len(parts) == 3 && parts[0] == contracts.ReferenceSteps:
				source, ok := specs[parts[1]]
				if !ok {
					return fmt.Errorf("unknown step reference %s", b.From)
				}
				kind = source.Outputs[parts[2]]
				available = dom[s.ID][parts[1]] && s.ID != parts[1]
			case len(parts) == 2 && parts[0] == contracts.ReferenceIncoming:
				available = s.ID != d.Start
				for _, p := range pred[s.ID] {
					k := specs[p].Outputs[parts[1]]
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
			if kind != field.Kind {
				return fmt.Errorf("reference %s has type %s, expected %s", b.From, kind, field.Kind)
			}
			if !available && !fallback {
				return fmt.Errorf("reference %s is not available on every path to %s", b.From, s.ID)
			}
		}
	}
	return nil
}
