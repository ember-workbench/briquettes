package workspacemanager

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/pkg/rsync"
)

func currentTestManager(t *testing.T) *Manager {
	t.Helper()
	m, err := New(Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: "/keys/client", KnownHosts: "/keys/hosts"}})
	require.NoError(t, err)
	return m
}

func currentTestRef(visit int) workspaceflow.CopyRef {
	return workspaceflow.CopyRef{ExecutionID: "job", Group: "development", RunID: "run", StepID: "implement", Visit: visit}
}

func completeTestCopy(t *testing.T, m *Manager, ref workspaceflow.CopyRef) string {
	t.Helper()
	p, err := m.CopyPath(ref)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(p, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(p, "content"), []byte("complete"), 0600))
	return p
}

func TestCurrentPublicationPreservesPreviousUntilReplacementComplete(t *testing.T) {
	ctx := context.Background()
	m := currentTestManager(t)
	_, found, err := m.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.False(t, found)
	first := currentTestRef(1)
	firstPath := completeTestCopy(t, m, first)
	require.NoError(t, m.publishCurrent(ctx, first))
	second := currentTestRef(2)
	require.Error(t, m.publishCurrent(ctx, second), "uncollected replacement cannot become current")
	current, found, err := m.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, first, current)
	require.FileExists(t, filepath.Join(firstPath, "content"))
	completeTestCopy(t, m, second)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, m.publishCurrent(cancelled, second), context.Canceled)
	current, _, err = m.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.Equal(t, first, current)
	require.NoError(t, m.publishCurrent(ctx, second))
	restarted, err := New(Config{Root: m.root, Transfer: m.transfer})
	require.NoError(t, err)
	current, found, err = restarted.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, second, current)
}

func TestCopyPathUsesFlatSaveIdentity(t *testing.T) {
	m := currentTestManager(t)
	ref := currentTestRef(1)
	path, err := m.CopyPath(ref)
	require.NoError(t, err)
	parent := filepath.Join(m.root, "executions", "job", "development", "copies")
	require.Equal(t, parent, filepath.Dir(path))
	require.Len(t, filepath.Base(path), 64)
	other := ref
	other.Visit = 2
	otherPath, err := m.CopyPath(other)
	require.NoError(t, err)
	require.NotEqual(t, path, otherPath)
}

func TestCurrentRejectsCorruptOrWrongIdentity(t *testing.T) {
	for _, content := range []string{
		`{`,
		`{"ExecutionID":"other"}`,
		`{"execution_id":"other","group":"development","run_id":"run","step_id":"implement","visit":1}`,
		`{"execution_id":"job","group":"development","run_id":"../escape","step_id":"implement","visit":1}`,
		`{"execution_id":"job","group":"development","run_id":"run","step_id":"implement","visit":1} {}`,
	} {
		t.Run(content, func(t *testing.T) {
			m := currentTestManager(t)
			group := filepath.Join(m.root, "executions", "job", "development")
			require.NoError(t, os.MkdirAll(group, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(group, "current.json"), []byte(content), 0600))
			_, _, err := m.readCurrent(context.Background(), "job", "development")
			require.Error(t, err)
		})
	}
}

func TestCurrentRejectsSymlinkedManagerPaths(t *testing.T) {
	m := currentTestManager(t)
	external := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(m.root, "executions"), 0700))
	require.NoError(t, os.Symlink(external, filepath.Join(m.root, "executions", "job")))
	_, _, err := m.readCurrent(context.Background(), "job", "development")
	require.Error(t, err)
	require.Error(t, m.publishCurrent(context.Background(), currentTestRef(1)))
	entries, err := os.ReadDir(external)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func saveTestInput() workspaceflow.SaveInput {
	return workspaceflow.SaveInput{
		Invocation: steps.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "development", WorkerRevision: "1"},
		Group:      "development", RunID: "run",
		Target: workspaceflow.Target{ID: "worker-a", Queue: "business", Endpoint: "worker-a", Generation: "process-1"},
	}
}

func recordTestSave(t *testing.T, m *Manager, input workspaceflow.SaveInput, basis *workspaceflow.CopyRef, ready bool) workspaceflow.CopyRef {
	t.Helper()
	ref := workspaceflow.CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}
	logicalInput := input
	logicalInput.Target = workspaceflow.Target{}
	digest, err := artifact.InputDigest(logicalInput)
	require.NoError(t, err)
	path, err := m.operationPath(ref)
	require.NoError(t, err)
	require.NoError(t, m.writeMetadata(context.Background(), path, saveRecord{Ref: ref, Basis: basis, Digest: digest, Ready: ready}))
	return ref
}

func TestPublishedSaveRetryNeedsNoWorker(t *testing.T) {
	m := currentTestManager(t)
	input := saveTestInput()
	ref := recordTestSave(t, m, input, nil, true)
	completeTestCopy(t, m, ref)
	require.NoError(t, m.publishCurrent(context.Background(), ref))
	saved, err := m.Save(context.Background(), input)
	require.NoError(t, err, "already published Save must not access nonexistent SSH keys or worker")
	require.Equal(t, ref, saved)
	input.BusinessFailed = true
	_, err = m.Save(context.Background(), input)
	require.Error(t, err, "same Save identity with different inputs must be rejected")
}

func TestReadySaveRecoversBeforePublicationWithoutWorker(t *testing.T) {
	for _, finalized := range []bool{false, true} {
		t.Run(map[bool]string{false: "staging", true: "finalized"}[finalized], func(t *testing.T) {
			m := currentTestManager(t)
			ctx := context.Background()
			previous := currentTestRef(1)
			oldPath := completeTestCopy(t, m, previous)
			require.NoError(t, m.publishCurrent(ctx, previous))
			input := saveTestInput()
			input.Invocation.Visit = 2
			input.BusinessFailed = true
			ref := recordTestSave(t, m, input, &previous, true)
			path, err := m.stagingPath(ref)
			require.NoError(t, err)
			if finalized {
				path = completeTestCopy(t, m, ref)
			} else {
				require.NoError(t, os.MkdirAll(path, 0700))
				require.NoError(t, os.WriteFile(filepath.Join(path, "content"), []byte("complete"), 0600))
			}
			saved, err := m.Save(ctx, input)
			require.NoError(t, err)
			require.Equal(t, ref, saved)
			current, _, err := m.readCurrent(ctx, "job", "development")
			require.NoError(t, err)
			require.Equal(t, ref, current)
			require.NoDirExists(t, oldPath)
			final, err := m.CopyPath(saved)
			require.NoError(t, err)
			require.FileExists(t, filepath.Join(final, "content"))
		})
	}
}

func TestCurrentSaveRetryPreservesReadyReplacement(t *testing.T) {
	for _, finalized := range []bool{false, true} {
		t.Run(map[bool]string{false: "staging", true: "finalized"}[finalized], func(t *testing.T) {
			m := currentTestManager(t)
			ctx := context.Background()
			firstInput := saveTestInput()
			first := recordTestSave(t, m, firstInput, nil, true)
			completeTestCopy(t, m, first)
			require.NoError(t, m.publishCurrent(ctx, first))
			secondInput := firstInput
			secondInput.Invocation.Visit = 2
			second := recordTestSave(t, m, secondInput, &first, true)
			pending, err := m.stagingPath(second)
			require.NoError(t, err)
			if finalized {
				pending = completeTestCopy(t, m, second)
			} else {
				require.NoError(t, os.MkdirAll(pending, 0700))
				require.NoError(t, os.WriteFile(filepath.Join(pending, "content"), []byte("replacement"), 0600))
			}
			_, err = m.Save(ctx, firstInput)
			require.NoError(t, err)
			require.DirExists(t, pending, "an older Save retry must not retire a recoverable successor")
			saved, err := m.Save(ctx, secondInput)
			require.NoError(t, err, "ready replacement must publish without worker access")
			require.Equal(t, second, saved)
		})
	}
}

func TestCompletedSaveCanBeAcknowledgedByReplacementWorker(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	input := saveTestInput()
	ref := recordTestSave(t, m, input, nil, true)
	path := completeTestCopy(t, m, ref)
	require.NoError(t, m.publishCurrent(ctx, ref))
	input.Target.ID = "worker-b"
	input.Target.Endpoint = "worker-b"
	input.Target.Generation = "replacement-process"
	saved, err := m.Save(ctx, input)
	require.NoError(t, err, "physical worker identity is not logical Save identity")
	require.Equal(t, ref, saved)
	data, err := os.ReadFile(filepath.Join(path, "content"))
	require.NoError(t, err)
	require.Equal(t, "complete", string(data))
	input.Invocation.WorkflowDigest = "changed-workflow"
	_, err = m.Save(ctx, input)
	require.Error(t, err, "logical invocation changes must still be rejected")
}

func TestStaleSaveCannotRewindOrContactWorker(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	input := saveTestInput()
	old := recordTestSave(t, m, input, nil, true)
	latest := currentTestRef(2)
	latestPath := completeTestCopy(t, m, latest)
	require.NoError(t, m.publishCurrent(ctx, latest))
	_, err := m.Save(ctx, input)
	require.ErrorContains(t, err, "superseded")
	oldPath, err := m.CopyPath(old)
	require.NoError(t, err)
	require.NoDirExists(t, oldPath)
	require.FileExists(t, filepath.Join(latestPath, "content"))
}

func TestIncompleteSaveCanRetryOnReplacementWorker(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	old := currentTestRef(1)
	completeTestCopy(t, m, old)
	require.NoError(t, m.publishCurrent(ctx, old))
	input := saveTestInput()
	input.Invocation.Visit = 2
	input.BusinessFailed = true
	ref := recordTestSave(t, m, input, &old, false)
	input.BusinessFailed = false
	input.Target.ID = "worker-b"
	input.Target.Endpoint = "worker-b"
	_, err := m.Save(ctx, input)
	// Missing SSH keys deliberately prevent collection, but the prior incomplete
	// attempt must not reject a new session's worker or mark the copy published.
	require.Error(t, err)
	require.NotContains(t, err.Error(), "different identity or inputs")
	path, err := m.operationPath(ref)
	require.NoError(t, err)
	var record saveRecord
	found, err := m.readMetadata(ctx, path, &record)
	require.NoError(t, err)
	require.True(t, found)
	logicalInput := input
	logicalInput.Target = workspaceflow.Target{}
	digest, err := artifact.InputDigest(logicalInput)
	require.NoError(t, err)
	require.Equal(t, digest, record.Digest)
	require.False(t, record.Ready)
	current, _, err := m.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.Equal(t, old, current)
}

func TestRetirementPreservesCurrentAndOtherGroups(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	old := currentTestRef(1)
	oldPath := completeTestCopy(t, m, old)
	current := currentTestRef(2)
	currentPath := completeTestCopy(t, m, current)
	require.NoError(t, m.publishCurrent(ctx, current))
	other := current
	other.Group = "review"
	otherPath := completeTestCopy(t, m, other)
	stage, err := m.stagingPath(currentTestRef(3))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(stage, 0700))
	require.NoError(t, m.retire(ctx, current))
	require.NoDirExists(t, oldPath)
	require.NoDirExists(t, stage)
	require.DirExists(t, currentPath)
	require.DirExists(t, otherPath)
	require.NoError(t, m.retire(ctx, current))
	require.Error(t, m.retire(ctx, old), "cannot retire against an obsolete current identity")
}

func TestSetupUsesCurrentIncludingAfterFailedWork(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	old := currentTestRef(1)
	latest := currentTestRef(2)
	path := completeTestCopy(t, m, latest)
	require.NoError(t, m.publishCurrent(ctx, latest))
	for _, source := range []*workspaceflow.CopyRef{nil, &old, &latest} {
		input := workspaceflow.SetupInput{Invocation: saveTestInput().Invocation, Group: "development", Source: source}
		selected, err := m.setupSource(ctx, input)
		require.NoError(t, err)
		require.Equal(t, path, selected)
	}
	wrong := old
	wrong.ExecutionID = "other"
	_, err := m.setupSource(ctx, workspaceflow.SetupInput{Invocation: saveTestInput().Invocation, Group: "development", Source: &wrong})
	require.Error(t, err)
}

func TestSetupDoesNotReinitializeMissingEstablishedState(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	input := workspaceflow.SetupInput{Invocation: saveTestInput().Invocation, Group: "development"}
	path, err := m.setupSource(ctx, input)
	require.NoError(t, err)
	require.Empty(t, path, "first use starts empty")
	old := currentTestRef(1)
	input.Source = &old
	_, err = m.setupSource(ctx, input)
	require.ErrorContains(t, err, "established")
}

func TestStaleCleanupCannotAccessWorker(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	latest := currentTestRef(2)
	completeTestCopy(t, m, latest)
	require.NoError(t, m.publishCurrent(ctx, latest))
	err := m.Cleanup(ctx, workspaceflow.CleanupInput{Target: saveTestInput().Target, Saved: currentTestRef(1)})
	require.ErrorContains(t, err, "superseded")
}

func TestRetirementFailureDoesNotInvalidatePublishedSave(t *testing.T) {
	m := currentTestManager(t)
	ctx := context.Background()
	input := saveTestInput()
	ref := recordTestSave(t, m, input, nil, true)
	completeTestCopy(t, m, ref)
	require.NoError(t, m.publishCurrent(ctx, ref))
	external := t.TempDir()
	sentinel := filepath.Join(external, "keep")
	require.NoError(t, os.WriteFile(sentinel, []byte("keep"), 0600))
	require.NoError(t, os.Symlink(external, filepath.Join(m.root, "executions", "job", "development", ".staging")))
	saved, err := m.Save(ctx, input)
	require.NoError(t, err, "retirement failure must not turn completed Save into failure")
	require.Equal(t, ref, saved)
	require.FileExists(t, sentinel)
	current, found, err := m.readCurrent(ctx, "job", "development")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, ref, current)
}
