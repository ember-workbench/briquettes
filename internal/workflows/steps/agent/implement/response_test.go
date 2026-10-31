package implement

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
	a, fake, input, _, _ := implementationFixture(t)
	call := func() (string, error) { r, err := a.Implement(context.Background(), input); return r.Outcome, err }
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
			answer := map[string]any{"code": code, "summary": "Local checks unavailable", "commit_title": "fix: task"}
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
