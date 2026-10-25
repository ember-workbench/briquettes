package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

func failureFixture(t *testing.T, contract string) (*Activities, *fakeHarness, func() (string, error), func() json.RawMessage) {
	t.Helper()
	ctx := context.Background()
	var a *Activities
	var fake *fakeHarness
	var call func() (string, error)
	var receipt func() json.RawMessage
	switch contract {
	case "implementation":
		activity, harness, input, _, _ := implementationFixture(t)
		a, fake = activity, harness
		call = func() (string, error) { r, err := a.Implement(ctx, input); return r.Outcome, err }
		receipt = func() json.RawMessage {
			digest, err := artifact.InputDigest(input)
			require.NoError(t, err)
			var result json.RawMessage
			found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result)
			require.NoError(t, err)
			require.True(t, found)
			return result
		}
	case "review":
		activity, harness, input, _, _ := reviewFixture(t)
		a, fake = activity, harness
		call = func() (string, error) { r, err := a.Review(ctx, input); return r.Outcome, err }
		receipt = func() json.RawMessage {
			digest, err := artifact.InputDigest(input)
			require.NoError(t, err)
			var result json.RawMessage
			found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result)
			require.NoError(t, err)
			require.True(t, found)
			return result
		}
	case "report":
		activity, harness, input := agentFixture(t)
		a, fake = activity, harness
		report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
		report.ResultContract = "report"
		call = func() (string, error) { r, err := a.Report(ctx, report); return r.Outcome, err }
		receipt = func() json.RawMessage {
			digest, err := artifact.InputDigest(report)
			require.NoError(t, err)
			var result json.RawMessage
			found, err := a.Receipts.LoadReceipt(ctx, report.Invocation, digest, &result)
			require.NoError(t, err)
			require.True(t, found)
			return result
		}
	default:
		t.Fatal("unknown fixture contract")
	}
	return a, fake, call, receipt
}

func TestAgentFailureReceiptReproducesNonRetryableError(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		for _, code := range []string{"blocked", "failed"} {
			t.Run(contract+"/"+code, func(t *testing.T) {
				_, fake, call, receipt := failureFixture(t, contract)
				fake.response = fmt.Sprintf(`{"code":%q,"summary":"Physical device validation is unavailable"}`, code)
				for range 2 {
					outcome, err := call()
					var app *temporal.ApplicationError
					require.ErrorAs(t, err, &app)
					require.Equal(t, "AgentFailure", app.Type())
					require.True(t, app.NonRetryable())
					require.Contains(t, app.Message(), "Physical device validation is unavailable")
					require.Contains(t, app.Message(), code)
					var details FailureDetails
					require.NoError(t, app.Details(&details))
					require.Equal(t, code, details.Code)
					require.Equal(t, "Physical device validation is unavailable", details.Summary)
					require.Equal(t, code, outcome)
					var saved struct{ Outcome, Summary string }
					require.NoError(t, json.Unmarshal(receipt(), &saved))
					require.Equal(t, code, saved.Outcome)
					require.Equal(t, "Physical device validation is unavailable", saved.Summary)
					// A changed model response must not replace the saved failure.
					fake.response = `{"summary":"should never run again"}`
				}
				require.Len(t, fake.requests, 1)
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

func TestAgentFailureReceiptWriteMustSucceedBeforeTerminalError(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		t.Run(contract, func(t *testing.T) {
			a, fake, call, _ := failureFixture(t, contract)
			receipts := &failingCompletion{ReceiptStore: a.Receipts, fail: true}
			a.Receipts = receipts
			fake.response = `{"code":"blocked","summary":"Need human assistance"}`
			_, err := call()
			require.ErrorContains(t, err, "receipt disk unavailable")
			fake.response = `{"code":"completed","summary":"Do not replace accepted failure","commit_title":"fix: task","report":"details"}`
			if contract == "review" {
				fake.response = `{"code":"approved","summary":"Do not replace accepted failure","feedback":"","commit_title":"fix: task"}`
			}
			receipts.fail = false
			_, err = call()
			var app *temporal.ApplicationError
			require.ErrorAs(t, err, &app)
			require.True(t, app.NonRetryable())
			require.Len(t, fake.requests, 1, "accepted answer survives completion receipt failure")
		})
	}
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
