package teams

import (
	"fmt"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/mcpserver/toolnames"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

// Validate evaluates declared Briquettes tool bindings for the Foreman and Experts.
// The first profile is the Foreman. Readiness is independent of capabilities.
func Validate(profiles []agents.Profile) []Feedback {
	result := []Feedback{}
	writes, unknownWrites := false, false
	for i, p := range profiles {
		if p.Summary.Archived {
			result = append(result, Feedback{Error: true, Message: fmt.Sprintf("Agent %s is archived.", p.Summary.Name)})
		}
		if !p.ConfigurationAvailable {
			result = append(result, Feedback{Message: fmt.Sprintf("Capabilities for %s are unconfirmed.", p.Summary.Name)})
			unknownWrites = true
			continue
		}
		tools := map[string]bool{}
		unconfirmed := false
		for _, b := range p.ToolServers {
			unconfirmed = unconfirmed || (b.AllTools && !b.Available)
			for _, tool := range b.Tools {
				tools[tool.Name] = true
			}
		}
		has := func(tool string) bool { return tools[tool] }
		unknownWrites = unknownWrites || unconfirmed
		writes = writes || has(sandboxexec.ToolPrefix+sandboxexec.WriteFile) || has(sandboxexec.ToolPrefix+sandboxexec.EditFile) || has(sandboxexec.ToolPrefix+sandboxexec.Bash)
		if i != 0 {
			continue
		}
		if !has(toolnames.GetWorkItem) || !has(toolnames.CompleteWorkItem) {
			if unconfirmed {
				result = append(result, Feedback{Message: "The Foreman's work item read and completion capabilities are unconfirmed."})
			} else {
				result = append(result, Feedback{Error: true, Message: "The Foreman cannot read and complete work items."})
			}
		}
		if len(profiles) > 1 && (!has(toolnames.ListExperts) || !has(toolnames.SendExpertMessage) || !has(toolnames.GetExpertResponse)) {
			if unconfirmed {
				result = append(result, Feedback{Message: "The Foreman's Expert delegation capabilities are unconfirmed."})
			} else {
				result = append(result, Feedback{Error: true, Message: "The Foreman cannot discover or delegate to Experts and retrieve responses."})
			}
		}
		if !has(toolnames.RequestSandbox) {
			message := "The Foreman cannot request sandbox preparation."
			if unconfirmed {
				message = "The Foreman's sandbox preparation capability is unconfirmed."
			}
			result = append(result, Feedback{Message: message})
		}
	}
	if !writes {
		message := "No Agent can modify sandbox files or execute commands."
		if unknownWrites {
			message = "Sandbox file modification or command capabilities are unconfirmed."
		}
		result = append(result, Feedback{Message: message})
	}
	return result
}
