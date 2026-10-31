package orchestrator

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

const workspaceSessionErrorType = "WorkspaceSessionFailed"

// workerSessions pins directories by configured worker, independently of the
// number of named directories or other workflows hosted by the same process.
type workerSessions struct {
	base     workflow.Context
	cancel   workflow.CancelFunc
	contexts map[string]workflow.Context
	order    []string
	failure  error
	closing  bool
}

func newWorkerSessions(ctx workflow.Context, cancel workflow.CancelFunc) *workerSessions {
	return &workerSessions{base: ctx, cancel: cancel, contexts: map[string]workflow.Context{}}
}

func (s *workerSessions) Context(worker definition.WorkerDescriptor, creationTimeout time.Duration) (workflow.Context, error) {
	if s.failure != nil {
		return nil, s.failure
	}
	if call, ok := s.contexts[worker.ID]; ok {
		if workflow.GetSessionInfo(call).SessionState == workflow.SessionStateFailed {
			return nil, s.fail(worker.ID)
		}
		return call, call.Err()
	}
	lifetime := workflow.GetInfo(s.base).WorkflowExecutionTimeout
	if lifetime <= 0 || creationTimeout <= 0 {
		return nil, fmt.Errorf("workspace session requires execution and scheduling timeouts")
	}
	base := workflow.WithActivityOptions(s.base, workflow.ActivityOptions{TaskQueue: worker.Queue})
	call, err := workflow.CreateSession(base, &workflow.SessionOptions{
		ExecutionTimeout: lifetime,
		CreationTimeout:  creationTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("create workspace session for worker %s: %w", worker.ID, err)
	}
	s.contexts[worker.ID] = call
	s.order = append(s.order, worker.ID)
	workflow.GetLogger(s.base).Info("Workspace worker session created", "worker_id", worker.ID, "session_id", workflow.GetSessionInfo(call).SessionID)
	workflow.Go(s.base, func(ctx workflow.Context) {
		call.Done().Receive(ctx, nil)
		if !s.closing && workflow.GetSessionInfo(call).SessionState == workflow.SessionStateFailed && s.failure == nil {
			s.fail(worker.ID)
		}
	})
	return call, nil
}

func (s *workerSessions) fail(workerID string) error {
	if s.failure == nil {
		s.failure = temporal.NewNonRetryableApplicationError(
			fmt.Sprintf("workspace session for worker %s failed", workerID),
			workspaceSessionErrorType, workflow.ErrSessionFailed,
		)
		s.cancel()
	}
	return s.failure
}

// Complete releases sessions in deterministic creation order without deleting
// local directories or turning user cancellation into a session-loss failure.
func (s *workerSessions) Complete() {
	s.closing = true
	for _, id := range s.order {
		workflow.CompleteSession(s.contexts[id])
	}
}
