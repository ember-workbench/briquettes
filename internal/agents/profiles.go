package agents

import (
	"slices"

	"github.com/google/uuid"
)

// Readiness describes the reported preparation of the desired revision.
type Readiness string

const (
	// ReadyCondition identifies the preparation signal independently of grant admission.
	ReadyCondition = "Ready"
	// EgressCondition identifies additional network grant admission.
	EgressCondition          = "EgressPoliciesApplied"
	conditionTrue            = "True"
	conditionFalse           = "False"
	actorTemplatePending     = "ActorTemplatePending"
	sandboxTemplatePreparing = "Preparing"
	acceptedCondition        = "Accepted"
	resolvedRefsCondition    = "ResolvedRefs"
	compatibleCondition      = "Compatible"

	// Ready means the desired revision was prepared successfully.
	Ready Readiness = "ready"
	// Pending means preparation is in progress or observations are stale.
	Pending Readiness = "pending"
	// Failed means preparation reported a failure.
	Failed Readiness = "failed"
	// Unknown means no conclusive Ready observation is available.
	Unknown Readiness = "unknown"
)

// SandboxTemplateSummary describes a retained template identity and reported readiness.
type SandboxTemplateSummary struct {
	ID        uuid.UUID
	Name      string
	Readiness Readiness
	Archived  bool
}

// Summary describes Agent identity, reported readiness and selected runtime configuration.
type Summary struct {
	ID                       ID
	Name, Description        string
	Archived                 bool
	Readiness                Readiness
	Harness, Provider, Model string
}

// Profile describes current configuration, including unresolved declared references.
// Related resources may change after archival; this is not an execution snapshot.
type Profile struct {
	NetworkPolicies                                          []NetworkPolicy
	Skills                                                   []string
	ToolServers                                              []ToolServer
	Subagents                                                []SubagentView
	Instructions                                             Prompt
	PromptSources                                            []PromptDocument
	Summary                                                  Summary
	ConfigurationAvailable, HarnessAvailable, ModelAvailable bool
	PreviousRevisionPrepared                                 bool
	Notices                                                  []Notice
}

// Notice describes independent Agent health feedback without provider diagnostics.
type Notice string

const (
	// ConfigurationRejected reports that the Agent configuration was rejected.
	ConfigurationRejected Notice = "configuration_rejected"
	// DependenciesUnresolved reports unresolved Agent configuration references.
	DependenciesUnresolved Notice = "dependencies_unresolved"
	// ConfigurationIncompatible reports incompatible configuration.
	ConfigurationIncompatible Notice = "configuration_incompatible"
	// NetworkAccessUnconfirmed reports that additional network grants were not confirmed.
	NetworkAccessUnconfirmed Notice = "network_access_unconfirmed"
	// ModelConfigurationRejected reports that the primary model configuration was rejected.
	ModelConfigurationRejected Notice = "model_configuration_rejected"
	// ModelDependenciesUnresolved reports unresolved model configuration references.
	ModelDependenciesUnresolved Notice = "model_dependencies_unresolved"
	// AgentHealthUnconfirmed reports other unconfirmed Agent health observations.
	AgentHealthUnconfirmed Notice = "agent_health_unconfirmed"
	// ModelHealthUnconfirmed reports other unconfirmed model health observations.
	ModelHealthUnconfirmed Notice = "model_health_unconfirmed"
	// ConfigurationWarning reports non-blocking configuration warnings.
	ConfigurationWarning Notice = "configuration_warning"
)

// ReportedNotices translates independent health observations into catalogue notices.
// Readiness is reported separately. Diagnostic strings and revision metadata are
// retained in the internal catalogue and never used as notice values.
func ReportedNotices(conditions, modelConditions []Condition, hasWarnings bool) []Notice {
	notices := []Notice{}
	for _, c := range conditions {
		if notice := agentConditionNotice(c); notice != "" && !slices.Contains(notices, notice) {
			notices = append(notices, notice)
		}
	}
	for _, c := range modelConditions {
		if notice := modelConditionNotice(c); notice != "" && !slices.Contains(notices, notice) {
			notices = append(notices, notice)
		}
	}
	if hasWarnings {
		notices = append(notices, ConfigurationWarning)
	}
	return notices
}

func agentConditionNotice(c Condition) Notice {
	if c.Status == conditionTrue || c.Type == ReadyCondition {
		return ""
	}
	if c.Type == EgressCondition {
		return NetworkAccessUnconfirmed
	}
	if c.Status == conditionFalse {
		switch c.Type {
		case acceptedCondition:
			return ConfigurationRejected
		case resolvedRefsCondition:
			return DependenciesUnresolved
		case compatibleCondition:
			return ConfigurationIncompatible
		}
	}
	return AgentHealthUnconfirmed
}

func modelConditionNotice(c Condition) Notice {
	if c.Status == conditionTrue {
		return ""
	}
	if c.Status == conditionFalse {
		switch c.Type {
		case acceptedCondition:
			return ModelConfigurationRejected
		case resolvedRefsCondition:
			return ModelDependenciesUnresolved
		}
	}
	return ModelHealthUnconfirmed
}

// ReportedReadiness interprets only Ready, independently of other conditions.
// Older observations cannot establish readiness for the desired generation.
func ReportedReadiness(generation int64, conditions []Condition) Readiness {
	return reportedReadiness(generation, conditions, actorTemplatePending)
}

// ReportedSandboxTemplateReadiness interprets the sandbox provider's Ready condition.
func ReportedSandboxTemplateReadiness(generation int64, conditions []Condition) Readiness {
	return reportedReadiness(generation, conditions, sandboxTemplatePreparing)
}

func reportedReadiness(generation int64, conditions []Condition, pendingReason string) Readiness {
	for _, c := range conditions {
		if c.Type != ReadyCondition {
			continue
		}
		if c.ObservedGeneration < generation {
			return Pending
		}
		switch c.Status {
		case conditionTrue:
			return Ready
		case conditionFalse:
			if c.Reason == pendingReason {
				return Pending
			}
			return Failed
		default:
			return Unknown
		}
	}
	return Unknown
}

// Prompt retains a declared library entry independently of available text.
type Prompt struct {
	Body, Library, Key string
	Available          bool
}

// PromptDocument describes a configured supporting library and current entries.
type PromptDocument struct {
	Name, Alias string
	Available   bool
	Entries     []PromptEntry
}

// PromptEntry is a current named entry in an available supporting prompt source.
type PromptEntry struct {
	Key, Body string
}

// ToolServer separates configured access from current tool advertisements.
type ToolServer struct {
	Name                                 string
	Available, AllTools, RequireApproval bool
	Tools                                []Tool
}

// Tool retains explicit selections when no advertisement can be resolved.
type Tool struct {
	Name, Description string
	Available         bool
}

// SubagentView retains the configured target and whether its details resolve.
type SubagentView struct {
	Alias, Target, Mode string
	Available           bool
}

// NetworkPolicy describes a declared additional grant, not total session access.
type NetworkPolicy struct {
	Name         string
	Available    bool
	Destinations []Destination
}
