package sandboxes

import (
	"context"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	sandboxLane     = "sandbox"
	providerTimeout = 30 * time.Second
	// WorkerTimeout allows the longest preparation attempt to record its final outcome.
	WorkerTimeout           = preparationTimeout + time.Minute
	preparationTimeout      = 10 * time.Minute
	lifecycleAttemptTimeout = 2 * time.Minute
	lifecycleRetryMax       = 10 * time.Second
	sandboxCleanupTimeout   = 2 * time.Minute
	creationFailure         = "Sandbox creation did not finish successfully."
	cloneUnconfirmed        = "Repository clone start was not confirmed; it may have started. It will not be started again automatically."
	cloneFailure            = "Repository clone did not finish successfully or could not be observed. It was not restarted."
)

// Runtime controls sandbox creation, clone execution and deletion.
type Runtime interface {
	RetryableLifecycle(error) bool
	Delete(context.Context, string) error
	Create(context.Context, CreateRequest) (RuntimeSandbox, error)
	Get(context.Context, string) (RuntimeSandbox, error)
	StartProcess(context.Context, string, StartRequest) (Process, error)
	ObserveProcess(context.Context, string, string) (Process, error)
}

// RepositoryResolver obtains the current repository URL by stable ID.
type RepositoryResolver interface {
	Resolve(context.Context, string) (repositories.Repository, error)
}

// WorkerDependencies supplies caller-owned dependencies for sandbox preparation and cleanup.
type WorkerDependencies struct {
	Repositories RepositoryResolver
	Transactions Transactions
	Queue        jobs.Scheduler
	Client       Runtime
	Repository   Checkpoints
	Locks        jobs.Locker
}

// Worker owns preparation and cleanup attempts across replicas.
type Worker struct{ deps WorkerDependencies }

// NewWorker wires sandbox preparation and cleanup using the supplied dependencies.
func NewWorker(deps WorkerDependencies) *Worker { return &Worker{deps: deps} }

// PrepareSandbox prepares a sandbox for an open work item.
func (s *Worker) PrepareSandbox(ctx context.Context, id string, createdAt time.Time) error {
	ctx = jobs.Context(ctx, id)
	unlock, err := s.deps.Locks.TryLock(ctx, id, sandboxLane)
	if err != nil {
		return err
	}
	defer unlock()
	w, err := s.deps.Repository.GetPreparation(ctx, workitems.ID(id))
	if err != nil || w.Status != StatusPreparing {
		return err
	}
	deadline := createdAt.Add(preparationTimeout)
	attempt, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if w.CloneStarted && w.Process == "" {
		return s.finishPreparation(ctx, id, cloneUnconfirmed)
	}
	if attempt.Err() != nil {
		return s.finishPreparation(ctx, id, "Sandbox preparation deadline exceeded.")
	}
	if !w.CloneStarted {
		started, err := s.startPreparationClone(ctx, attempt, id, createdAt, &w)
		if err != nil || !started {
			return err
		}
	}
	return s.observePreparationClone(ctx, attempt, id, createdAt, w)
}

func (s *Worker) startPreparationClone(ctx, attempt context.Context, id string, createdAt time.Time, w *Preparation) (bool, error) {
	repo, err := s.deps.Repositories.Resolve(attempt, w.RepositoryID)
	if err != nil || !repo.Available || repo.Archived {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, s.finishPreparation(ctx, id, "The repository is unavailable for sandbox preparation.")
	}
	if w.ID == "" && w.TemplateArchived {
		return false, s.finishPreparation(ctx, id, "The assigned sandbox template is archived or has been replaced.")
	}

	box, ready, err := s.checkpointPreparationSandbox(ctx, attempt, id, createdAt, w)
	if err != nil || !ready {
		return false, err
	}

	p, err := s.startRepositoryClone(attempt, box.ID, w.BaseBranch, repo.URL)
	if err != nil || p.ID == "" {
		return false, s.finishPreparation(ctx, id, cloneUnconfirmed)
	}
	preparing, err := s.deps.Repository.UpdateCloneProcess(ctx, workitems.ID(id), p.ID)
	if err != nil || !preparing {
		return false, err
	}
	w.ID, w.Process, w.ExpiresAt = box.ID, p.ID, &box.ExpiresAt
	return true, nil
}

func (s *Worker) checkpointPreparationSandbox(ctx, attempt context.Context, id string, createdAt time.Time, w *Preparation) (RuntimeSandbox, bool, error) {
	box, err := s.requestPreparationSandbox(attempt, id, w)
	if err != nil {
		return box, false, s.preparationError(ctx, id, createdAt, err, creationFailure)
	}
	if w.ID != "" && box.ID != w.ID {
		return box, false, s.finishPreparation(ctx, id, creationFailure)
	}
	ready := readyForClone(box) && attempt.Err() == nil
	preparing, err := s.deps.Repository.UpdateProvider(ctx, workitems.ID(id), box, ready)
	if err != nil || !preparing {
		return box, false, err
	}
	if !ready {
		if box.ID != "" && box.ExpiresAt.After(time.Now()) && creationPending(box) {
			return box, false, jobs.RetryAfter(jobs.RetryInterval)
		}
		return box, false, s.finishPreparation(ctx, id, creationFailure)
	}
	return box, true, nil
}

func readyForClone(box RuntimeSandbox) bool {
	return box.ID != "" && box.State == RuntimeReady && box.Operation == "" && box.ExpiresAt.After(time.Now())
}

func (s *Worker) requestPreparationSandbox(attempt context.Context, id string, w *Preparation) (RuntimeSandbox, error) {
	create, stop := context.WithTimeout(attempt, lifecycleAttemptTimeout)
	defer stop()
	request := CreateRequest{RequestID: id + "/sandbox", Template: w.Template}
	if w.ID == "" {
		return s.deps.Client.Create(create, request)
	}
	box, err := s.deps.Client.Get(create, string(w.ID))
	// Get observes pending creation. The idempotent request advances it.
	if err == nil && box.ID == w.ID && creationPending(box) {
		return s.deps.Client.Create(create, request)
	}
	return box, err
}

func creationPending(box RuntimeSandbox) bool {
	return box.State == RuntimePreparing || box.Operation != ""
}

func (s *Worker) startRepositoryClone(attempt context.Context, id ProviderID, branch, url string) (Process, error) {
	start, stop := context.WithTimeout(attempt, providerTimeout)
	defer stop()
	return s.deps.Client.StartProcess(start, string(id), StartRequest{
		Command: []string{"git", "clone", "--branch", branch, "--", url, CheckoutPath},
		CWD:     WorkspacePath,
		Env:     map[string]string{"GIT_TERMINAL_PROMPT": "0"},
	})
}

func (s *Worker) observePreparationClone(ctx, attempt context.Context, id string, createdAt time.Time, w Preparation) error {
	live, err := s.deps.Client.Get(attempt, string(w.ID))
	if err != nil {
		return s.preparationError(ctx, id, createdAt, err, cloneFailure)
	}
	if live.State != RuntimeReady || live.Operation != "" || !live.ExpiresAt.After(time.Now()) {
		return s.finishPreparation(ctx, id, cloneFailure)
	}
	p, err := s.deps.Client.ObserveProcess(attempt, string(w.ID), w.Process)
	if err != nil {
		return s.preparationError(ctx, id, createdAt, err, cloneFailure)
	}
	if p.ExitCode == nil || *p.ExitCode != 0 {
		return s.finishPreparation(ctx, id, cloneFailure)
	}
	if w.ExpiresAt == nil || !w.ExpiresAt.After(time.Now()) {
		return s.finishPreparation(ctx, id, "Sandbox expired before repository preparation completed.")
	}
	return s.finishPreparation(ctx, id, "")
}

func (s *Worker) preparationError(ctx context.Context, id string, createdAt time.Time, err error, failure string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	elapsed := time.Since(createdAt)
	if s.deps.Client.RetryableLifecycle(err) && elapsed < preparationTimeout {
		return jobs.RetryAfter(jobs.Backoff(elapsed, lifecycleRetryMax))
	}
	slog.WarnContext(ctx, "sandbox preparation failed", "error", err)
	return s.finishPreparation(ctx, id, failure)
}

// DeleteSandbox cleans up a closed work item’s sandbox.
func (s *Worker) DeleteSandbox(ctx context.Context, id string) error {
	ctx = jobs.Context(ctx, id)
	unlock, err := s.deps.Locks.TryLock(ctx, id, sandboxLane)
	if err != nil {
		return err
	}
	defer unlock()
	box, err := s.deps.Repository.UpdateDeletionDeadline(ctx, workitems.ID(id), time.Now().Add(sandboxCleanupTimeout))
	if err != nil || box.Status != StatusDeleting {
		return err
	}
	outcome := IdentityMissing
	if box.ID != "" {
		outcome = DeletionUnconfirmed
		if remaining := time.Until(box.DeleteDeadline); remaining > 0 {
			call, cancel := context.WithTimeout(ctx, min(remaining, providerTimeout))
			err := s.deps.Client.Delete(call, string(box.ID))
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil {
				outcome = DeletionConfirmed
			} else if s.deps.Client.RetryableLifecycle(err) {
				return jobs.RetryAfter(jobs.Backoff(sandboxCleanupTimeout-remaining, lifecycleRetryMax))
			} else {
				slog.WarnContext(ctx, "sandbox deletion failed", "error", err)
			}
		}
	}
	var result Summary
	result.SettleCleanup(outcome)
	return s.deps.Repository.UpdateDeletionStatus(ctx, workitems.ID(id), result)
}

func (s *Worker) finishPreparation(ctx context.Context, id, failure string) error {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, workitems.ID(id))
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if !open {
		return nil
	}
	state, _, err := s.deps.Repository.GetStatus(ctx, workitems.ID(id))
	if err != nil || !state.SettlePreparation(failure) {
		return err
	}
	if err := s.deps.Repository.UpdateStatus(ctx, workitems.ID(id), state); err != nil {
		return err
	}
	if err := s.deps.Queue.Insert(ctx, jobs.NotifyForeman{WorkItemID: id}); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}
