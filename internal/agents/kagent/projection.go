package kagent

import (
	"cmp"

	"github.com/google/uuid"
	api "github.com/kagent-dev/kagent/go/api/v1alpha3"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/ember-workbench/briquettes/internal/agents"
)

const (
	runtimeKagent = "kagent"
	runtimeCodex  = "codex"
	runtimeClaude = "claude"
	runtimeBYO    = "byo"
)

func agent(id uuid.UUID, obj *api.Agent) *agents.Agent {
	a := &agents.Agent{
		ID:                       agents.ID(id),
		HarnessName:              obj.Spec.HarnessRef.Name,
		DesiredRevision:          obj.Status.DesiredRevision,
		LatestSuccessfulRevision: obj.Status.LatestSuccessfulRevision,
		Generation:               obj.Generation,
		ObservedGeneration:       obj.Status.ObservedGeneration,
		WorkloadImage:            ptr.Deref(obj.Status.WorkloadImage, ""),
		Warnings:                 obj.Status.Warnings,
		Conditions:               conditions(obj.Status.Conditions),
	}

	if ref := obj.Spec.Template.Ref; ref != nil {
		a.TemplateName = ref.Name
	}
	for _, ref := range obj.Spec.EgressPolicyRefs {
		grant := agents.PolicyReference{Name: ref.Name}
		if kind := ref.GroupKind(); kind != api.EgressPolicyGroupKind {
			grant.ExternalKind = kind.String()
		}
		a.EgressPolicies = append(a.EgressPolicies, grant)
	}
	return a
}

func sandboxTemplate(id uuid.UUID, obj *api.SandboxTemplate) *agents.SandboxTemplate {
	return &agents.SandboxTemplate{ID: id, Readiness: agents.ReportedSandboxTemplateReadiness(obj.Generation, conditions(obj.Status.Conditions))}
}

func harness(id uuid.UUID, obj *api.Harness) *agents.Harness {
	return &agents.Harness{
		ID: id, Runtime: harnessRuntime(obj.Spec),
		Models:        harnessModels(obj),
		WorkloadImage: ptr.Deref(obj.Spec.Workload.Image, ""),
	}
}

func harnessRuntime(spec api.HarnessSpec) string {
	switch {
	case spec.Kagent != nil:
		return runtimeKagent
	case spec.Codex != nil:
		return runtimeCodex
	case spec.Claude != nil:
		return runtimeClaude
	case spec.BYO != nil:
		return runtimeBYO
	default:
		return ""
	}
}

func conditions(values []metav1.Condition) []agents.Condition {
	out := make([]agents.Condition, 0, len(values))
	for _, c := range values {
		out = append(out, agents.Condition{
			Type: c.Type, Status: string(c.Status),
			Reason: c.Reason, Message: c.Message,
			ObservedGeneration: c.ObservedGeneration,
			LastTransitionTime: c.LastTransitionTime.Time,
		})
	}
	return out
}

func model(id uuid.UUID, obj *api.ModelConfig) *agents.ModelConfig {
	return &agents.ModelConfig{
		ID:                 id,
		Provider:           string(cmp.Or(obj.Spec.Provider, api.ModelProviderOpenAI)),
		Model:              obj.Spec.Model,
		ObservedGeneration: obj.Status.ObservedGeneration,
		Conditions:         conditions(obj.Status.Conditions),
	}
}

func modelReference(owner string, ref api.ModelConfigReference) agents.ModelReference {
	kind, target := ref.Target(owner)
	result := agents.ModelReference{Namespace: target.Namespace, Name: target.Name}
	if kind != api.ModelConfigGroupKind {
		result.ExternalKind = kind.String()
	}
	return result
}

func template(id uuid.UUID, obj *api.AgentTemplate) *agents.AgentTemplate {
	spec := &obj.Spec
	t := &agents.AgentTemplate{
		ID:               id,
		Description:      spec.Description,
		SystemPrompt:     spec.SystemPrompt,
		StructuredOutput: spec.OutputSchema != nil || spec.OutputSchemaFrom != nil,
		StrictOutput:     spec.OutputSchemaStrict,
	}
	if ref := spec.SystemPromptFrom; ref != nil {
		t.PromptFrom = &agents.PromptReference{Library: ref.Name, Key: ref.Key}
	}
	if prompt := spec.PromptTemplate; prompt != nil {
		for _, source := range prompt.DataSources {
			t.PromptSources = append(t.PromptSources, agents.PromptSource{Name: source.Name, Alias: source.Alias})
		}
	}
	if spec.ModelConfig != nil {
		ref := modelReference(obj.Namespace, *spec.ModelConfig)
		t.Model = &ref
	}
	for _, binding := range spec.Tools {
		if m := binding.MCP; m != nil {
			kind, ref := m.Server.Target(obj.Namespace)
			t.MCP = append(t.MCP, agents.MCPBinding{
				Namespace:       ref.Namespace,
				GroupKind:       kind.String(),
				Name:            ref.Name,
				Tools:           m.Tools,
				RequireApproval: m.RequireApproval,
			})
		}
		if a := binding.SubAgent; a != nil {
			t.Subagents = append(t.Subagents, agents.Subagent{
				Alias:    a.Name,
				Template: ptr.Deref(a.TemplateRef, corev1.LocalObjectReference{}).Name,
				Mode:     string(cmp.Or(a.Mode, api.SubAgentModeHandoff)),
			})
		}
	}
	for _, skill := range spec.Skills {
		t.Skills = append(t.Skills, skill.Name)
	}
	for _, plugin := range spec.Plugins {
		t.Skills = append(t.Skills, plugin.Skills...)
	}
	return t
}

func harnessModels(obj *api.Harness) map[agents.ModelPurpose]agents.ModelReference {
	h := obj.Spec.Kagent
	if h == nil {
		return nil
	}
	refs := make(map[agents.ModelPurpose]agents.ModelReference)
	if h.Memory != nil {
		refs[agents.MemoryModel] = modelReference(obj.Namespace, h.Memory.ModelConfigRef)
	}
	if c := h.Compaction; c != nil && c.Summarizer != nil && c.Summarizer.ModelConfigRef != nil {
		refs[agents.SummarizerModel] = modelReference(obj.Namespace, *c.Summarizer.ModelConfigRef)
	}
	return refs
}

func policy(id uuid.UUID, obj *api.EgressPolicy) *agents.EgressPolicy {
	p := &agents.EgressPolicy{ID: id}
	for _, destination := range obj.Spec.Destinations {
		headers := make([]string, 0, len(destination.Rules))
		// External policies can still use the single-rule field in kagent 1.1.
		//nolint:staticcheck // Read the deprecated field until kagent removes it.
		if single := destination.Authentication; single != nil {
			headers = append(headers, single.Header)
		}
		for _, rule := range destination.Rules {
			headers = append(headers, rule.Header)
		}
		p.Destinations = append(p.Destinations, agents.Destination{Origin: destination.Origin, Headers: headers})
	}
	return p
}

func library(_ uuid.UUID, obj *corev1.ConfigMap) *agents.PromptLibrary {
	return &agents.PromptLibrary{Entries: obj.Data}
}
