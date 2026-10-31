package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

func TestAgentWorkerRegistersOnlyAdvertisedType(t *testing.T) {
	for _, tc := range []struct{ operation, activity string }{
		{"agent.implement", "ImplementV1"},
		{"agent.review", "ReviewV1"},
		{"agent.report", "ReportV1"},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			registrations, err := activityRegistrations(configuration{
				Descriptor: definition.WorkerDescriptor{Operations: []string{tc.operation}},
				CodeVisit:  &codevisit.Activities{Client: &codevisit.Client{}},
			})
			require.NoError(t, err)
			require.Len(t, registrations, 1)
			require.Equal(t, tc.activity, registrations[0].Name)
		})
	}
}
