package sandboxes

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type workerProbe struct {
	preparation *Preparation
	repository  repositories.Repository
	resolveErr  error
	command     []string
	resolvedID  string
	lifecycleStore
	Runtime
	process   string
	starts    int
	creates   int
	pending   bool
	deletion  Deletion
	deleted   []string
	deleteErr error
}

func (p *workerProbe) worker() *Worker {
	return NewWorker(WorkerDependencies{Transactions: p, Client: p, Repository: p, Locks: p, Queue: p, Repositories: p})
}

func (p *workerProbe) TryLock(context.Context, string, string) (func(), error) { return func() {}, nil }
func (p *workerProbe) GetPreparation(context.Context, workitems.ID) (Preparation, error) {
	if p.preparation != nil {
		return *p.preparation, nil
	}
	return Preparation{Summary: p.state, ID: "box", CloneStarted: true, Process: p.process}, nil
}
func (p *workerProbe) Resolve(_ context.Context, id string) (repositories.Repository, error) {
	p.resolvedID = id
	return p.repository, p.resolveErr
}
func (p *workerProbe) Create(context.Context, CreateRequest) (RuntimeSandbox, error) {
	p.creates++
	p.pending = false
	return RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: *p.state.ExpiresAt}, nil
}
func (p *workerProbe) StartProcess(_ context.Context, _ string, request StartRequest) (Process, error) {
	p.command = request.Command
	p.starts++
	return Process{ID: "started"}, nil
}
func (p *workerProbe) UpdateProvider(context.Context, workitems.ID, RuntimeSandbox, bool) (bool, error) {
	return true, nil
}
func (p *workerProbe) UpdateCloneProcess(context.Context, workitems.ID, string) (bool, error) {
	return true, nil
}
func (p *workerProbe) Get(context.Context, string) (RuntimeSandbox, error) {
	if p.pending {
		return RuntimeSandbox{ID: "box", State: RuntimePreparing, Operation: OperationPending, ExpiresAt: *p.state.ExpiresAt}, nil
	}
	return RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: *p.state.ExpiresAt}, nil
}
func (p *workerProbe) ObserveProcess(context.Context, string, string) (Process, error) {
	if p.closed {
		p.state.Status = "deleting"
	}
	return Process{ExitCode: new(int32)}, nil
}
func (p *workerProbe) UpdateDeletionDeadline(context.Context, workitems.ID, time.Time) (Deletion, error) {
	return p.deletion, nil
}
func (p *workerProbe) UpdateDeletionStatus(_ context.Context, _ workitems.ID, state Summary) error {
	p.state = state
	return nil
}
func (p *workerProbe) Delete(_ context.Context, id string) error {
	p.deleted = append(p.deleted, id)
	return p.deleteErr
}
func (p *workerProbe) RetryableLifecycle(error) bool { return true }

func TestPrepareSandboxResumesCloneCheckpoint(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, process, status string
		closed                bool
	}{
		{"unconfirmed clone", "", "error", false},
		{"completed clone", "process", "prepared", false},
		{"closed during clone", "process", "deleting", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expiry := time.Now().Add(time.Hour)
			p := &workerProbe{process: tc.process}
			p.state = Summary{Status: "preparing", ExpiresAt: &expiry}
			p.closed = tc.closed
			require.NoError(t, p.worker().PrepareSandbox(t.Context(), "item", time.Now()))
			require.Zero(t, p.starts)
			require.Equal(t, tc.status, string(p.state.Status))
			if tc.closed {
				require.Empty(t, p.queued)
				return
			}
			require.Equal(t, []jobs.Args{jobs.NotifyForeman{WorkItemID: "item"}}, p.queued)
			if tc.process == "" {
				require.Contains(t, p.state.Error, "not confirmed")
			}
		})
	}
}

func TestDeleteSandboxRespectsRetainedDeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, id             string
		remaining            time.Duration
		failure, errorResult error
		status               string
		calls                []string
	}{
		{"confirmed", "box", time.Hour, nil, nil, "deleted", []string{"box"}},
		{"missing identity", "", time.Hour, nil, nil, "error", nil},
		{"expired", "box", -time.Hour, nil, nil, "error", nil},
		{"retryable", "box", time.Hour, context.DeadlineExceeded, jobs.RetryAfter(time.Second), "deleting", []string{"box"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &workerProbe{deletion: Deletion{ID: ProviderID(tc.id), Status: "deleting", DeleteDeadline: time.Now().Add(tc.remaining)}, deleteErr: tc.failure}
			p.state.Status = "deleting"
			require.ErrorIs(t, p.worker().DeleteSandbox(t.Context(), "item"), tc.errorResult)
			require.Equal(t, tc.status, string(p.state.Status))
			require.Equal(t, tc.calls, p.deleted)
		})
	}
}

func TestPrepareSandboxResolvesCurrentRemoteAndRetainsBranch(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	for _, unavailable := range []bool{false, true} {
		p := &workerProbe{repository: repositories.Repository{ID: "41", URL: "https://github.com/example/renamed.git", DefaultBranch: "other", Available: true}}
		p.state = Summary{Status: "preparing", ExpiresAt: &expiry}
		p.preparation = &Preparation{Summary: p.state, RepositoryID: "41", BaseBranch: "retained", Template: "sandbox"}
		if unavailable {
			p.resolveErr = errors.New("inaccessible")
		}
		require.NoError(t, p.worker().PrepareSandbox(t.Context(), "item", time.Now()))
		require.Equal(t, "41", p.resolvedID)
		if unavailable {
			require.Zero(t, p.starts)
			require.Equal(t, "error", string(p.state.Status))
		} else {
			require.Equal(t, []string{"git", "clone", "--branch", "retained", "--", "https://github.com/example/renamed.git", CheckoutPath}, p.command)
			require.Equal(t, "prepared", string(p.state.Status))
		}
	}
}

func TestPrepareSandboxRejectsArchivedTemplateBeforeAllocation(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	p := &workerProbe{repository: repositories.Repository{ID: "41", URL: "https://github.com/example/repo.git", Available: true}}
	p.state = Summary{Status: "preparing", ExpiresAt: &expiry}
	p.preparation = &Preparation{Summary: p.state, RepositoryID: "41", BaseBranch: "main", Template: "development", TemplateArchived: true}
	require.NoError(t, p.worker().PrepareSandbox(t.Context(), "item", time.Now()))
	require.Equal(t, "error", string(p.state.Status))
	require.Contains(t, p.state.Error, "template")
	require.Zero(t, p.creates)
	require.Zero(t, p.starts)
}

func TestPrepareSandboxRecoversAllocatedSandboxAfterTemplateArchival(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	p := &workerProbe{repository: repositories.Repository{ID: "41", URL: "https://github.com/example/repo.git", Available: true}}
	p.state = Summary{Status: "preparing", ExpiresAt: &expiry}
	p.preparation = &Preparation{Summary: p.state, RepositoryID: "41", BaseBranch: "main", ID: "box", Template: "development", TemplateArchived: true}
	require.NoError(t, p.worker().PrepareSandbox(t.Context(), "item", time.Now()))
	require.Equal(t, "prepared", string(p.state.Status))
	require.Zero(t, p.creates)
	require.Equal(t, 1, p.starts)
}

func TestPrepareSandboxAdvancesPendingAllocatedSandboxAfterTemplateArchival(t *testing.T) {
	expiry := time.Now().Add(time.Hour)
	p := &workerProbe{pending: true, repository: repositories.Repository{ID: "41", URL: "https://github.com/example/repo.git", Available: true}}
	p.state = Summary{Status: "preparing", ExpiresAt: &expiry}
	p.preparation = &Preparation{Summary: p.state, RepositoryID: "41", BaseBranch: "main", ID: "box", Template: "development", TemplateArchived: true}
	require.NoError(t, p.worker().PrepareSandbox(t.Context(), "item", time.Now()))
	require.Equal(t, "prepared", string(p.state.Status))
	require.Equal(t, 1, p.creates)
	require.Equal(t, 1, p.starts)
}
