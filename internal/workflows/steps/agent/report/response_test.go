package report

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

func responseFixture(t *testing.T) (*Activities, *fakeHarness, func() (string, error), func() bool) {
	t.Helper()
	a, fake, input := agentFixture(t)
	call := func() (string, error) { r, err := a.Report(context.Background(), input); return r.Outcome, err }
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
			answer := map[string]any{"code": code, "summary": "Local checks unavailable", "report": "Findings"}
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

func TestAgentRejectsMalformedResponseWithoutSavingReceipt(t *testing.T) {
	a, fake, input := agentFixture(t)
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext, Workspace: input.Workspace}

	for _, response := range []string{
		`{"code":"unknown","summary":"reason","report":"details"}`,
		`{"code":"completed","summary":" ","report":"Findings"}`,
		`{"code":"completed","report":"Findings"}`,
		`{"code":"completed","summary":"reason","report":"Findings","unexpected":true}`,
	} {
		fake.response = response
		_, err := a.Report(context.Background(), report)
		require.Error(t, err, response)
		var app *temporal.ApplicationError
		if temporal.IsApplicationError(err) {
			require.ErrorAs(t, err, &app)
			require.False(t, app.NonRetryable(), "malformed responses must remain retryable")
		}
		digest, err := artifact.InputDigest(report)
		require.NoError(t, err)
		var saved json.RawMessage
		found, err := a.Receipts.LoadReceipt(context.Background(), report.Invocation, digest, &saved)
		require.NoError(t, err)
		require.False(t, found)
	}
}

func TestInvalidReportCodeDoesNotPublishContent(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"blocked","summary":"Need human assistance","report":"partial content"}`
	storeRoot := t.TempDir()
	store, err := artifact.New(storeRoot)
	require.NoError(t, err)
	a.Publisher = store
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext, Workspace: input.Workspace}

	_, err = a.Report(context.Background(), report)
	require.ErrorContains(t, err, `invalid agent response code "blocked"`)
	_, err = os.Stat(filepath.Join(storeRoot, report.ExecutionID, "objects"))
	require.True(t, os.IsNotExist(err), "invalid reports must not publish partial content")
}
