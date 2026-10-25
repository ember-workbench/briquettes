package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

func failureFixture(t *testing.T, contract string) (*Activities, *fakeHarness, func() (string, error), func() bool) {
	t.Helper()
	ctx := context.Background()
	var a *Activities
	var fake *fakeHarness
	var call func() (string, error)
	var inv execution.Invocation
	var input any
	switch contract {
	case "implementation":
		activity, harness, request, _, _ := implementationFixture(t)
		a, fake, inv, input = activity, harness, request.Invocation, request
		call = func() (string, error) { r, err := a.Implement(ctx, request); return r.Outcome, err }
	case "review":
		activity, harness, request, _, _ := reviewFixture(t)
		a, fake, inv, input = activity, harness, request.Invocation, request
		call = func() (string, error) { r, err := a.Review(ctx, request); return r.Outcome, err }
	case "report":
		activity, harness, request := agentFixture(t)
		report := ReportInput{Invocation: request.Invocation, AgentContext: request.AgentContext}
		report.ResultContract = "report"
		a, fake, inv, input = activity, harness, report.Invocation, report
		call = func() (string, error) { r, err := a.Report(ctx, report); return r.Outcome, err }
	default:
		t.Fatal("unknown fixture contract")
	}
	receipt := func() bool {
		digest, err := artifact.InputDigest(input)
		require.NoError(t, err)
		var saved json.RawMessage
		found, err := a.Receipts.LoadReceipt(ctx, inv, digest, &saved)
		require.NoError(t, err)
		return found
	}
	return a, fake, call, receipt
}

func TestAgentFailureDoesNotSaveReceiptAndManualRetryRunsAgent(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		for _, code := range []string{"blocked", "failed"} {
			t.Run(contract+"/"+code, func(t *testing.T) {
				a, fake, call, receipt := failureFixture(t, contract)
				// A failure must not depend on completion receipt storage being writable.
				receipts := &failingCompletion{ReceiptStore: a.Receipts, fail: true}
				a.Receipts = receipts
				fake.response = fmt.Sprintf(`{"code":%q,"summary":"GitHub access is unavailable"}`, code)
				_, err := call()
				var app *temporal.ApplicationError
				require.ErrorAs(t, err, &app)
				require.Equal(t, "AgentFailure", app.Type())
				require.True(t, app.NonRetryable())
				var details FailureDetails
				require.NoError(t, app.Details(&details))
				require.Equal(t, code, details.Code)
				require.Equal(t, "GitHub access is unavailable", details.Summary)
				require.False(t, receipt(), "failure must not create a completion receipt")
				receipts.fail = false
				// Once access is fixed, retrying the exact same invocation must run again.
				success := "completed"
				switch contract {
				case "implementation":
					fake.response = `{"code":"completed","summary":"Access fixed","commit_title":"fix: task"}`
				case "review":
					success = "approved"
					fake.response = `{"code":"approved","summary":"Access fixed","feedback":"","commit_title":"fix: review"}`
				case "report":
					fake.response = `{"code":"completed","summary":"Access fixed","report":"Findings"}`
				}
				outcome, err := call()
				require.NoError(t, err)
				require.Equal(t, success, outcome)
				require.Len(t, fake.requests, 2, "neither an accepted-answer nor completion receipt may cache failure")
				require.True(t, receipt(), "successful retry still saves a receipt")
				_, err = call()
				require.NoError(t, err)
				require.Len(t, fake.requests, 2, "successful result recovery must still avoid repeating agent work")
			})
		}
	}
}

func TestReviewCodeReplacesVerdictWithoutChangingRevisionOutcome(t *testing.T) {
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

func TestReviewRejectsCodeConflictingWithVerdict(t *testing.T) {
	a, fake, input, _, _ := reviewFixture(t)
	fake.response = `{"code":"approved","approved":false,"summary":"Reviewed","feedback":"Fix the bug","commit_title":"fix: review"}`
	_, err := a.Review(context.Background(), input)
	require.Error(t, err)
}

func TestAgentRejectsInvalidFailureResponseWithoutSavingReceipt(t *testing.T) {
	a, fake, input := agentFixture(t)
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	for _, response := range []string{
		`{"code":"unknown","summary":"reason","report":"details"}`,
		`{"code":"blocked","summary":" "}`,
		`{"code":"blocked"}`,
		`{"code":"blocked","summary":"reason","unexpected":true}`,
	} {
		fake.response = response
		_, err := a.Report(context.Background(), report)
		require.Error(t, err, response)
		var app *temporal.ApplicationError
		if temporal.IsApplicationError(err) {
			require.ErrorAs(t, err, &app)
			require.False(t, app.NonRetryable(), "malformed responses must not become accepted failures")
		}
		digest, err := artifact.InputDigest(report)
		require.NoError(t, err)
		var saved json.RawMessage
		found, err := a.Receipts.LoadReceipt(context.Background(), report.Invocation, digest, &saved)
		require.NoError(t, err)
		require.False(t, found)
	}
}

func TestBlockedReportDoesNotPublishContent(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"blocked","summary":"Need human assistance","report":"partial content"}`
	storeRoot := t.TempDir()
	store, err := artifact.New(storeRoot)
	require.NoError(t, err)
	a.Publisher = store
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err = a.Report(context.Background(), report)
	var app *temporal.ApplicationError
	require.ErrorAs(t, err, &app)
	_, err = os.Stat(filepath.Join(storeRoot, report.JobID, "objects"))
	require.True(t, os.IsNotExist(err), "blocked reports must not publish partial content")
}
