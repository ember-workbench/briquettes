package integration

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspacemanager"
	"github.com/ember-workbench/briquettes/pkg/rsync"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
	"github.com/stretchr/testify/require"
)

const workspaceReplacementPayloadSize = 2 << 20

func TestManagedWorkspaceSaveExcludesGeneratedCredentialsAndKeepsNativeHistory(t *testing.T) {
	fixture := newManagedProofFixture(t, managedworkspace.EndpointA)
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	target, err := fixture.manager.target(ctx)
	require.NoError(t, err)
	target.Queue = managedworkspace.SharedQueue
	config := workspacemanager.Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: managedworkspace.SSHClientKey, KnownHosts: managedworkspace.SSHKnownHosts}}
	manager, err := workspacemanager.New(config)
	require.NoError(t, err)
	files := map[string]string{
		"workspaces/working/conversations/report/native-home/.claude/mcp.json":                      "generated-secret",
		"workspaces/working/conversations/report/native-home/.claude/projects/project/native.jsonl": "conversation history",
		"workspaces/working/workspace/.claude/mcp.json":                                             "checked-in project configuration",
	}
	for name, body := range files {
		path := filepath.Join(fixture.manager.seed, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	}
	input := fixture.input(1).Request.Setup
	input.Target = target
	_, err = manager.Setup(ctx, input)
	require.NoError(t, err)
	// Seed the worker through the real transfer surface; Save publishes the first
	// manager generation instead of fabricating a historical CopyPath directory.
	require.NoError(t, managedProofRsync(ctx, target.Endpoint, managedworkspace.SSHPort, fixture.manager.seed+"/", managedProofRemote(input.Invocation, input.Group), true))
	saved, err := manager.Save(ctx, workspaceflow.SaveInput{Invocation: input.Invocation, Group: input.Group, RunID: "saved", Target: target})
	require.NoError(t, err)
	// Reconstruct the manager against the same store: successful copies need no
	// in-memory reservation or transfer journal to survive manager replacement.
	restarted, err := workspacemanager.New(config)
	require.NoError(t, err)
	copyPath, err := restarted.CopyPath(saved)
	require.NoError(t, err)
	for name, body := range files {
		data, err := os.ReadFile(filepath.Join(copyPath, name))
		if body == "generated-secret" {
			require.ErrorIs(t, err, os.ErrNotExist)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, body, string(data))
	}
	require.NoError(t, restarted.Cleanup(ctx, workspaceflow.CleanupInput{Target: target, Saved: saved}))
}

func TestManagedWorkspaceReplacementReusesFilesAndRestoresFailedWork(t *testing.T) {
	fixture := newManagedProofFixture(t, managedworkspace.EndpointA)
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	target, err := fixture.manager.target(ctx)
	require.NoError(t, err)
	target.Queue = managedworkspace.SharedQueue
	config := workspacemanager.Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: managedworkspace.SSHClientKey, KnownHosts: managedworkspace.SSHKnownHosts}}
	manager, err := workspacemanager.New(config)
	require.NoError(t, err)
	input := fixture.input(1).Request.Setup
	input.Target = target
	_, err = manager.Setup(ctx, input)
	require.NoError(t, err)
	large := make([]byte, workspaceReplacementPayloadSize)
	_, err = rand.Read(large)
	require.NoError(t, err)
	files := map[string][]byte{
		"workspaces/working/workspace/unchanged.bin":                                           large,
		"workspaces/working/workspace/changed.txt":                                             []byte("first version"),
		"workspaces/working/conversations/implement/native-home/.codex/sessions/history.jsonl": []byte("first turn\n"),
		"workspaces/working/conversations/implement.conversation.json":                         []byte(`{"native_id":"exact-session"}`),
		"receipts/implement/1.json":                                                            []byte(`{"accepted":true}`),
		"history-outbox/pending/retained.json":                                                 []byte("undelivered original"),
	}
	for name, body := range files {
		path := filepath.Join(fixture.manager.seed, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, body, 0600))
	}
	upload := func() {
		t.Helper()
		require.NoError(t, managedProofRsync(ctx, target.Endpoint, managedworkspace.SSHPort, fixture.manager.seed+"/", managedProofRemote(input.Invocation, input.Group), true))
	}
	upload()
	firstInput := workspaceflow.SaveInput{Invocation: input.Invocation, Group: input.Group, RunID: "run", Target: target}
	first, err := manager.Save(ctx, firstInput)
	require.NoError(t, err)
	firstPath, err := manager.CopyPath(first)
	require.NoError(t, err)
	unchangedName := "workspaces/working/workspace/unchanged.bin"
	changedName := "workspaces/working/workspace/changed.txt"
	unchangedInfo, err := os.Stat(filepath.Join(firstPath, unchangedName))
	require.NoError(t, err)
	changedInfo, err := os.Stat(filepath.Join(firstPath, changedName))
	require.NoError(t, err)
	files[changedName] = []byte("partial failed edit")
	files["workspaces/working/conversations/implement/native-home/.codex/sessions/history.jsonl"] = []byte("first turn\nfailed turn\n")
	for _, name := range []string{changedName, "workspaces/working/conversations/implement/native-home/.codex/sessions/history.jsonl"} {
		require.NoError(t, os.WriteFile(filepath.Join(fixture.manager.seed, name), files[name], 0600))
	}
	upload()

	// Measure the same basis selection using rsync's bounded summary, before Save
	// retires it. A new empty destination must not resend the large unchanged file.
	probe := managedProofRsyncCommand(ctx, target.Endpoint, managedworkspace.SSHPort, managedProofRemote(input.Invocation, input.Group), t.TempDir()+"/", false, "--link-dest="+firstPath, "--dry-run", "--stats")
	output, err := probe.CombinedOutput()
	require.NoError(t, err, string(output))
	match := regexp.MustCompile(`Total transferred file size: ([0-9,]+) bytes`).FindSubmatch(output)
	require.Len(t, match, 2, string(output))
	transferred, err := strconv.Atoi(strings.ReplaceAll(string(match[1]), ",", ""))
	require.NoError(t, err)
	require.Less(t, transferred, workspaceReplacementPayloadSize)

	secondInput := firstInput
	secondInput.Invocation.Visit = 2
	secondInput.BusinessFailed = true
	second, err := manager.Save(ctx, secondInput)
	require.NoError(t, err)
	secondPath, err := manager.CopyPath(second)
	require.NoError(t, err)
	newUnchanged, err := os.Stat(filepath.Join(secondPath, unchangedName))
	require.NoError(t, err)
	require.True(t, os.SameFile(unchangedInfo, newUnchanged), "unchanged payload must share its basis inode")
	newChanged, err := os.Stat(filepath.Join(secondPath, changedName))
	require.NoError(t, err)
	require.False(t, os.SameFile(changedInfo, newChanged))
	require.NoDirExists(t, firstPath)
	entries, err := os.ReadDir(filepath.Dir(secondPath))
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the current payload remains")
	require.NoError(t, manager.Cleanup(ctx, workspaceflow.CleanupInput{Target: target, Saved: second}))
	// A response lost before worker cleanup can retry after the worker files are
	// gone. No recollection may overwrite the published partial edits/history.
	saved, err := manager.Save(ctx, secondInput)
	require.NoError(t, err)
	require.Equal(t, second, saved)

	restarted, err := workspacemanager.New(config)
	require.NoError(t, err)
	fixture.manager.endpoint = managedworkspace.EndpointB
	restoreTarget, err := fixture.manager.target(ctx)
	require.NoError(t, err)
	restoreTarget.Queue = managedworkspace.SharedQueue
	input.Target = restoreTarget
	input.Source = &first // Old reference is identity, not a rollback request.
	_, err = restarted.Setup(ctx, input)
	require.NoError(t, err)
	restored := t.TempDir()
	require.NoError(t, managedProofRsync(ctx, restoreTarget.Endpoint, managedworkspace.SSHPort, managedProofRemote(input.Invocation, input.Group), restored+"/", false))
	for name, expected := range files {
		actual, err := os.ReadFile(filepath.Join(restored, name))
		require.NoError(t, err, name)
		require.Equal(t, expected, actual, name)
	}
	// Final workflow status has no deletion hook: saved state remains available.
	require.DirExists(t, secondPath)
	require.NoError(t, restarted.Cleanup(ctx, workspaceflow.CleanupInput{Target: restoreTarget, Saved: second}))
}
