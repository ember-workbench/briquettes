package teams

import (
	"fmt"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/toolnames"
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
		tools, unconfirmed := declaredTools(p)
		unknownWrites = unknownWrites || unconfirmed
		writes = writes || canModifySandbox(tools)
		if i == 0 {
			result = append(result, foremanFeedback(tools, unconfirmed, len(profiles) > 1)...)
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

func declaredTools(profile agents.Profile) (map[string]bool, bool) {
	tools := map[string]bool{}
	unconfirmed := false
	for _, binding := range profile.ToolServers {
		unconfirmed = unconfirmed || (binding.AllTools && !binding.Available)
		for _, tool := range binding.Tools {
			tools[tool.Name] = true
		}
	}
	return tools, unconfirmed
}

func canModifySandbox(tools map[string]bool) bool {
	return tools[sandboxexec.ToolPrefix+sandboxexec.WriteFile] ||
		tools[sandboxexec.ToolPrefix+sandboxexec.EditFile] ||
		tools[sandboxexec.ToolPrefix+sandboxexec.Bash]
}

func foremanFeedback(tools map[string]bool, unconfirmed, hasExperts bool) []Feedback {
	var result []Feedback
	if !tools[toolnames.GetWorkItem] {
		result = append(result, capabilityFeedback(unconfirmed,
			"The Foreman's work item read capability is unconfirmed.",
			"The Foreman cannot read work items."))
	}
	if hasExperts && !canDelegate(tools) {
		result = append(result, capabilityFeedback(unconfirmed,
			"The Foreman's Expert delegation capabilities are unconfirmed.",
			"The Foreman cannot discover or delegate to Experts and retrieve responses."))
	}
	if !tools[toolnames.RequestSandbox] {
		f := capabilityFeedback(unconfirmed,
			"The Foreman's sandbox preparation capability is unconfirmed.",
			"The Foreman cannot request sandbox preparation.")
		f.Error = false
		result = append(result, f)
	}
	return result
}

func canDelegate(tools map[string]bool) bool {
	return tools[toolnames.ListExperts] && tools[toolnames.SendExpertMessage] && tools[toolnames.GetExpertResponse]
}

func capabilityFeedback(unconfirmed bool, warning, missing string) Feedback {
	if unconfirmed {
		return Feedback{Message: warning}
	}
	return Feedback{Error: true, Message: missing}
}
