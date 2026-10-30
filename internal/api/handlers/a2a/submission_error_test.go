package a2a

import (
	"errors"
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
)

func TestSavedSubmissionErrorRetainsA2AIdentity(t *testing.T) {
	err := a2aError(&executionapp.SubmissionError{Submission: executionapp.Submission{ExecutionID: "run", PlanID: "plan"}, Cause: errors.New("reply lost")})
	var protocolError *a2a.Error
	require.ErrorAs(t, err, &protocolError)
	require.Equal(t, "run", protocolError.Details["execution_id"])
	require.Equal(t, "plan", protocolError.Details["plan_id"])
}
