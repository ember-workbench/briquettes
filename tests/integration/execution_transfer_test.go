package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
)

func TestExecutionTransferRetainsCheckoutConversationAndReceipts(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip("requires rsync")
	}
	ctx := context.Background()
	f, reporter, responses := newConversationFixture(t)
	root := filepath.Join(filepath.Dir(f.remote), "workspaces")
	receipts, err := artifact.NewExecutionStore(root, "development")
	require.NoError(t, err)
	f.activities.Receipts, reporter.Receipts, reporter.Publisher = receipts, receipts, receipts
	boxes, err := capture.OpenExecutionOutbox(root, "development", t.TempDir(), 32<<20)
	require.NoError(t, err)
	reporter.Agent.Capture = capture.NewFactory(boxes, events.Model{Backend: "mock"}, nil)
	prepared := f.prepare(t, "working", 1)
	f.prepare(t, "second", 1)
	source := f.path(t, prepared.Workspace)
	require.NoError(t, os.WriteFile(filepath.Join(source, "code.txt"), []byte("committed"), 0600))
	_, err = f.activities.Commit(ctx, codevisit.CommitInput{Invocation: workspaceInvocation("commit", 1), Workspace: prepared.Workspace, CommitMessage: "fix: accepted"})
	require.NoError(t, err)
	input := conversationInput()
	first, err := reporter.Report(ctx, input)
	require.NoError(t, err)
	nativeID := responses.requests[0].SessionDir
	require.NoError(t, os.WriteFile(filepath.Join(source, "code.txt"), []byte("dirty"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, ".gitignore"), []byte("ignored\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "ignored"), []byte("ignored state"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "untracked"), []byte("untracked state"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "tool"), []byte("#!/bin/sh\n"), 0700))
	destination := t.TempDir()
	command := exec.CommandContext(ctx, "rsync", "-a", filepath.Join(root, "executions")+"/", filepath.Join(destination, "executions")+"/")
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	// The old copy is inaccessible, so success cannot accidentally use source state.
	require.NoError(t, boxes.Close())
	require.NoError(t, os.Rename(root, root+"-offline"))
	manager, err := workspace.New(destination, "development")
	require.NoError(t, err)
	restored, err := artifact.NewExecutionStore(destination, "development")
	require.NoError(t, err)
	reporter.Workspaces, reporter.Receipts, reporter.Publisher = manager, restored, restored
	restoredBoxes, err := capture.OpenExecutionOutbox(destination, "development", t.TempDir(), 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(restoredBoxes.Close) // Best-effort cleanup.
	reporter.Agent.Capture = capture.NewFactory(restoredBoxes, events.Model{Backend: "mock"}, nil)
	retried, err := reporter.Report(ctx, input)
	require.NoError(t, err)
	require.Equal(t, first, retried)
	require.Len(t, responses.requests, 1, "accepted result must be recovered without another turn")
	input.Visit++
	_, err = reporter.Report(ctx, input)
	require.NoError(t, err)
	require.Len(t, responses.requests, 2)
	require.NotEmpty(t, responses.requests[1].ResumeID)
	require.NotEqual(t, nativeID, responses.requests[1].SessionDir)
	checkout := filepath.Join(destination, "executions", "job", "development", "workspaces", "working", "workspace")
	for name, expected := range map[string]string{"code.txt": "dirty", "ignored": "ignored state", "untracked": "untracked state"} {
		body, err := os.ReadFile(filepath.Join(checkout, name))
		require.NoError(t, err)
		require.Equal(t, expected, string(body))
	}
	require.NotEmpty(t, f.git(checkout, "rev-parse", "HEAD"))
	info, err := os.Stat(filepath.Join(checkout, "tool"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0700), info.Mode().Perm())
	group := filepath.Join(destination, "executions", "job", "development")
	for _, name := range []string{"workspaces/second/identity.json", "workspaces/working/intents/standalone/commit-1.json", "receipts/commit/1.json", "receipts/report/1.json"} {
		_, err := os.Stat(filepath.Join(group, name))
		require.NoError(t, err, name)
	}
	records, err := restoredBoxes.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.NotEmpty(t, records)
}
