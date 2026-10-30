package review

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

func responseFixture(t *testing.T) (*Activities, *fakeHarness, func() (string, error), func() bool) {
	t.Helper()
	a, fake, input, _, _ := reviewFixture(t)
	call := func() (string, error) { r, err := a.Review(context.Background(), input); return r.Outcome, err }
	receipt := func() bool {
		digest, err := artifact.InputDigest(input)
		require.NoError(t, err)
		var saved json.RawMessage
		found, err := a.Receipts.LoadReceipt(context.Background(), input.Invocation, digest, &saved)
		require.NoError(t, err)
		return found
	}
	return a, fake, call, receipt
}

func TestRejectsInvalidCodesWithoutSavingReceipts(t *testing.T) {
	for _, code := range []string{"blocked", "failed", "", "missing"} {
		t.Run(code, func(t *testing.T) {
			_, fake, call, receipt := responseFixture(t)
			answer := map[string]any{"code": code, "summary": "Local checks unavailable", "commit_title": "fix: task", "feedback": "Fix the handler"}
			if code == "missing" {
				delete(answer, "code")
				code = ""
			}
			response, err := json.Marshal(answer)
			require.NoError(t, err)
			fake.response = string(response)
			for range 2 {
				_, err = call()
				require.ErrorContains(t, err, fmt.Sprintf("invalid agent response code %q", code))
				require.False(t, receipt())
				var app *temporal.ApplicationError
				if temporal.IsApplicationError(err) {
					require.ErrorAs(t, err, &app)
					require.False(t, app.NonRetryable())
				}
			}
			require.Len(t, fake.requests, 2, "invalid responses must not create accepted answers")
		})
	}
}

func TestReviewCodeAloneDeterminesRevisionOutcome(t *testing.T) {
	for _, code := range []string{"approved", "changes_requested"} {
		t.Run(code, func(t *testing.T) {
			a, fake, input, _, _ := reviewFixture(t)
			fake.response = fmt.Sprintf(`{"code":%q,"summary":"Reviewed","feedback":"Fix the bug","commit_title":"fix: review"}`, code)
			result, err := a.Review(context.Background(), input)
			require.NoError(t, err)
			require.Equal(t, code, result.Outcome)
		})
	}
}

func TestReviewRejectsRemovedApprovedField(t *testing.T) {
	for _, approved := range []bool{true, false} {
		a, fake, input, _, _ := reviewFixture(t)
		fake.response = fmt.Sprintf(`{"code":"approved","approved":%t,"summary":"Reviewed","feedback":"","commit_title":"fix: review"}`, approved)
		_, err := a.Review(context.Background(), input)
		require.ErrorContains(t, err, `unknown field "approved"`)
	}
}

func TestReviewFeedbackPresenceBeforeAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{name: "missing"},
		{name: "null", field: `,"feedback":null`},
		{name: "explicit empty", field: `,"feedback":""`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, fake, call, receipt := responseFixture(t)
			fake.response = `{"code":"approved","summary":"Reviewed","commit_title":"fix: review"` + tc.field + `}`
			for range 2 {
				_, err := call()
				if tc.valid {
					require.NoError(t, err)
					require.True(t, receipt())
				} else {
					require.ErrorContains(t, err, "feedback must be a string")
					require.False(t, receipt())
				}
			}
			if tc.valid {
				require.Len(t, fake.requests, 1, "accepted answer must be reused")
			} else {
				require.Len(t, fake.requests, 2, "rejected answer must not be accepted durably")
			}
		})
	}
}
