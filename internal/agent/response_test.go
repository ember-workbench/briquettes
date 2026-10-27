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

func responseFixture(t *testing.T, contract string) (*Activities, *fakeHarness, func() (string, error), func() bool) {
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

func TestAgentRejectsInvalidCodesWithoutSavingReceipts(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		for _, code := range []string{"blocked", "failed", "", "missing"} {
			t.Run(contract+"/"+code, func(t *testing.T) {
				_, fake, call, receipt := responseFixture(t, contract)
				answer := map[string]any{"code": code, "summary": "Local checks unavailable", "commit_title": "fix: task"}
				switch contract {
				case "review":
					answer["feedback"] = "Fix the handler"
				case "report":
					delete(answer, "commit_title")
					answer["report"] = "Findings"
				}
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
					var app *temporal.ApplicationError
					if temporal.IsApplicationError(err) {
						require.ErrorAs(t, err, &app)
						require.False(t, app.NonRetryable())
					}
					require.False(t, receipt(), "invalid responses must not create a completion receipt")
				}
				require.Len(t, fake.requests, 2, "invalid responses must not create an accepted-answer receipt")
			})
		}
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

func TestAgentRejectsMalformedResponseWithoutSavingReceipt(t *testing.T) {
	a, fake, input := agentFixture(t)
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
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
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err = a.Report(context.Background(), report)
	require.ErrorContains(t, err, `invalid agent response code "blocked"`)
	_, err = os.Stat(filepath.Join(storeRoot, report.JobID, "objects"))
	require.True(t, os.IsNotExist(err), "invalid reports must not publish partial content")
}
