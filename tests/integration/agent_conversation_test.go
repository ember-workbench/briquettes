package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type conversationResponses struct {
	requests []harness.Request
	respond  func(harness.Request) (string, error)
}

func newConversationFixture(t *testing.T) (*workspaceGitFixture, *report.Activities, *conversationResponses) {
	t.Helper()
	f := newWorkspaceGitFixture(t)
	responses := &conversationResponses{}
	native, err := harness.New(harness.Config{
		Backend: harness.BackendMock,
		MockResponse: func(request harness.Request) (string, error) {
			responses.requests = append(responses.requests, request)
			if responses.respond != nil {
				return responses.respond(request)
			}
			return `{"code":"completed","summary":"reported","report":"Findings"}`, nil
		},
	})
	require.NoError(t, err)
	activity := &report.Activities{
		Agent: &agentinvocation.Briquettes{
			Executor: &agent.Executor{Harness: native},
		},
		Workspaces: f.activities.Workspaces,
		Receipts:   f.activities.Receipts,
		Publisher:  f.activities.Receipts.(*artifact.Store),
	}
	return f, activity, responses
}

func conversationInput() report.Input {
	invocation := workspaceInvocation("report", 1)
	return report.Input{
		Invocation:   invocation,
		Workspace:    workspace.For(invocation, "development", "working"),
		Conversation: "resume",
		TaskTitle:    "Investigate",
	}
}

func TestResumeExactRoleConversation(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	_, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	input.Visit++
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, responses.requests[0].SessionDir, responses.requests[1].SessionDir)
	require.NotEmpty(t, responses.requests[1].ResumeID)

	input.StepID = "another-report"
	input.Visit = 1
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.NotEqual(t, responses.requests[0].SessionDir, responses.requests[2].SessionDir)
	require.Empty(t, responses.requests[2].ResumeID)

	input.ExecutionID = "other-execution"
	input.Workspace.ExecutionID = input.ExecutionID
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.NotEqual(t, responses.requests[2].SessionDir, responses.requests[3].SessionDir)
}

func TestAcceptedTurnRetryDoesNotAppendPrompt(t *testing.T) {
	f, activity, responses := newConversationFixture(t)
	input := conversationInput()
	first, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	receipt := filepath.Join(filepath.Dir(f.remote), "receipts", "job", "receipts", "report", "1.json")
	require.NoError(t, os.Remove(receipt))
	recovered, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, first, recovered)
	require.Len(t, responses.requests, 1)
}

func TestInterruptedTurnResumesAfterPreviousProcessStops(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	responses.respond = func(request harness.Request) (string, error) {
		path := filepath.Join(request.Repo, "partial.txt")
		if len(responses.requests) == 1 {
			require.NoError(t, os.WriteFile(path, []byte("unfinished"), 0600))
			return "", errors.New("interrupted turn")
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "unfinished", string(data))
		require.Equal(t, responses.requests[0].Prompt, request.Prompt)
		return `{"code":"completed","summary":"recovered","report":"Findings"}`, nil
	}
	_, err := activity.Report(context.Background(), input)
	require.ErrorContains(t, err, "interrupted turn")
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.Len(t, responses.requests, 2)
	require.Equal(t, responses.requests[0].SessionDir, responses.requests[1].SessionDir)
	require.NotEmpty(t, responses.requests[1].ResumeID)
}

func TestMissingConversationHistoryFailsBeforeAnotherTurn(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	_, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(filepath.Join(responses.requests[0].SessionDir, ".mock", "sessions")))
	input.Visit++
	_, err = activity.Report(context.Background(), input)
	require.ErrorContains(t, err, "native history")
	require.Len(t, responses.requests, 1)
}

func TestFreshConversationModeCleansTemporaryHomes(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	input.Conversation = "fresh"
	_, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	input.Visit++
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.NotEqual(t, responses.requests[0].SessionDir, responses.requests[1].SessionDir)
	for _, request := range responses.requests {
		_, err := os.Stat(request.SessionDir)
		require.True(t, os.IsNotExist(err))
	}
}

func TestConversationRejectsChangedRuntime(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	input.Runtime = &agentconfig.Runtime{
		Harness: "codex", Model: "original-model",
		Provider: agentconfig.Provider{
			URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY",
		},
	}
	_, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	input.Visit++
	input.Runtime.Model = "different-model"
	_, err = activity.Report(context.Background(), input)
	require.ErrorContains(t, err, "identity changed")
	require.Len(t, responses.requests, 1)
}

func TestResumedAttemptsHaveSeparateCaptureSessions(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	box, err := capture.OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, box.Close()) })
	activity.Agent.Capture = capture.NewFactory(box, events.Model{
		Backend: "mock", SelectionPolicy: "unknown",
	}, nil)
	responses.respond = func(harness.Request) (string, error) {
		if len(responses.requests) == 1 {
			return "", errors.New("interrupted")
		}
		return `{"code":"completed","summary":"recovered","report":"Findings"}`, nil
	}
	input := conversationInput()
	_, err = activity.Report(context.Background(), input)
	require.Error(t, err)
	_, err = activity.Report(context.Background(), input)
	require.NoError(t, err)
	records, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	ids := []string{}
	for _, record := range records {
		if record.Format == "session.started" {
			ids = append(ids, record.Correlation.SessionID)
		}
	}
	require.Len(t, ids, 2)
	require.NotEqual(t, ids[0], ids[1])
	require.Equal(t, responses.requests[0].SessionDir, responses.requests[1].SessionDir)
}

func TestRetainedConversationReceivesRefreshedSource(t *testing.T) {
	f, reporter, responses := newConversationFixture(t)
	first := f.prepare(t, "working", 1)
	activity := &implement.Activities{
		Agent: reporter.Agent, Workspaces: f.activities.Workspaces,
		Receipts: f.activities.Receipts, Checkouts: f.activities.Client,
	}
	responses.respond = func(harness.Request) (string, error) {
		return `{"code":"completed","summary":"implemented","commit_title":"fix: task"}`, nil
	}
	input := implement.Input{
		Invocation: workspaceInvocation("implement", 1),
		Workspace:  first.Workspace, Conversation: "resume",
		TaskTitle: "Implement", Repository: "https://github.com/a/b.git",
		BaseBranch: "main", WorkingBranch: "factory/job",
	}
	_, err := activity.Implement(context.Background(), input)
	require.NoError(t, err)
	newBase := f.git(f.remote, "commit-tree", first.Candidate.Commit+"^{tree}", "-p", first.Candidate.Commit, "-m", "new baseline")
	f.git(f.remote, "update-ref", "refs/heads/main", newBase)
	refreshed := f.prepare(t, "working", 2)
	require.Equal(t, newBase, refreshed.Candidate.Commit)
	input.Visit++
	_, err = activity.Implement(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, responses.requests[0].SessionDir, responses.requests[1].SessionDir)
	require.NotEmpty(t, responses.requests[1].ResumeID)
	require.Contains(t, responses.requests[1].Prompt, newBase)
}
