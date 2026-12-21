package agents

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReportedReadiness(t *testing.T) {
	for _, test := range []struct {
		name       string
		conditions []Condition
		want       Readiness
	}{
		{name: "absent", want: Unknown},
		{name: "unknown", conditions: []Condition{{Type: "Ready", Status: "Unknown", ObservedGeneration: 2}}, want: Unknown},
		{name: "pending", conditions: []Condition{{Type: "Ready", Status: "False", Reason: "ActorTemplatePending", ObservedGeneration: 2}}, want: Pending},
		{name: "failed", conditions: []Condition{{Type: "Ready", Status: "False", Reason: "Blocked", ObservedGeneration: 2}}, want: Failed},
		{name: "stale", conditions: []Condition{{Type: "Ready", Status: "True", ObservedGeneration: 1}}, want: Pending},
		{name: "ready with grant failure", conditions: []Condition{{Type: "Ready", Status: "True", ObservedGeneration: 2}, {Type: "EgressPoliciesApplied", Status: "False", ObservedGeneration: 2}}, want: Ready},
	} {
		t.Run(test.name, func(t *testing.T) { require.Equal(t, test.want, ReportedReadiness(2, test.conditions)) })
	}
}

func TestReportedNotices(t *testing.T) {
	conditions := []Condition{
		{Type: "Ready", Status: "False", Reason: "PreparationFailed", Message: "private namespace"},
		{Type: "Accepted", Status: "False", Message: "private configuration"},
		{Type: "ResolvedRefs", Status: "False", Reason: "private resource", Message: "private namespace/resource"},
		{Type: "Compatible", Status: "True"},
		{Type: "EgressPoliciesApplied", Status: "Unknown"},
		{Type: "new-provider-condition", Status: "False"},
		{Type: "other-provider-condition", Status: "Unknown"},
	}
	modelConditions := []Condition{
		{Type: "Accepted", Status: "False", Message: "private provider configuration"},
		{Type: "ResolvedRefs", Status: "Unknown"},
	}
	require.Equal(t, []Notice{
		"configuration_rejected", "dependencies_unresolved", "network_access_unconfirmed",
		"agent_health_unconfirmed", "model_configuration_rejected", "model_health_unconfirmed", "configuration_warning",
	}, ReportedNotices(conditions, modelConditions, true))
	require.Empty(t, ReportedNotices(nil, nil, false))
}
