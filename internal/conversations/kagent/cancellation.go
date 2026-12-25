package kagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"

	"github.com/ember-workbench/briquettes/internal/logging"
)

const cancellationPageSize = 100

// CancelRequests lists the recorded conversation's tasks and requests
// cancellation of every nonterminal task, including turns started by notices.
// It follows pagination, omits transcripts and artifacts, and continues after
// individual task failures. The returned error wraps the first failure; ctx
// bounds all provider I/O. Completed tasks and retained history are preserved.
func (c *Delivery) CancelRequests(ctx context.Context, workItemID, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("cancel conversation: missing session identity")
	}
	agentClient, err := c.agents.ForSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("connect to cancel conversation: %w", err)
	}
	defer agentClient.Destroy()
	historyLength := 0
	request := &a2a.ListTasksRequest{ContextID: sessionID, PageSize: cancellationPageSize, HistoryLength: &historyLength}
	var failures cancellationFailures
	for {
		page, err := listCancellationPage(ctx, agentClient, request)
		if err != nil {
			return errors.Join(failures.first, err)
		}
		taskErrors := cancelListedTasks(ctx, agentClient, workItemID, sessionID, page.Tasks)
		failures.recordPage(ctx, workItemID, sessionID, page.Tasks, taskErrors)
		if page.NextPageToken == "" {
			break
		}
		if page.NextPageToken == request.PageToken {
			return errors.Join(failures.first, fmt.Errorf("task listing repeated pagination token"))
		}
		request.PageToken = page.NextPageToken
	}
	if failures.first != nil {
		return fmt.Errorf("%d task cancellations failed: %w", failures.count, failures.first)
	}
	return nil
}

func listCancellationPage(ctx context.Context, agentClient *a2aclient.Client, request *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	page, err := agentClient.ListTasks(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("list conversation tasks for cancellation: %w", err)
	}
	if page == nil {
		return nil, fmt.Errorf("list conversation tasks returned no page")
	}
	if len(page.Tasks) > cancellationPageSize {
		return nil, fmt.Errorf("task listing exceeded requested page size")
	}
	return page, nil
}

func cancelListedTasks(ctx context.Context, agentClient *a2aclient.Client, workItemID, sessionID string, tasks []*a2a.Task) []error {
	// Each page bounds concurrency and memory. Slow provider calls cannot
	// prevent other tasks in the batch from receiving cancellation.
	taskErrors := make([]error, len(tasks))
	var batch sync.WaitGroup
	for index, task := range tasks {
		batch.Go(func() {
			taskErrors[index] = cancelListedTask(ctx, agentClient, workItemID, sessionID, task)
		})
	}
	batch.Wait()
	return taskErrors
}

func cancelListedTask(ctx context.Context, agentClient *a2aclient.Client, workItemID, sessionID string, task *a2a.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if task == nil || task.ID == "" || task.ContextID != sessionID {
		return fmt.Errorf("listed task identity mismatch during cancellation")
	}
	if task.Status.State.Terminal() {
		return nil
	}
	return cancelConversationTask(ctx, agentClient, workItemID, sessionID, task.ID)
}

type cancellationFailures struct {
	first error
	count int
}

func (f *cancellationFailures) recordPage(ctx context.Context, workItemID, sessionID string, tasks []*a2a.Task, taskErrors []error) {
	for index, taskErr := range taskErrors {
		if taskErr == nil {
			continue
		}
		f.count++
		if f.first == nil {
			f.first = taskErr
		}
		taskID := ""
		if task := tasks[index]; task != nil {
			taskID = string(task.ID)
		}
		slog.ErrorContext(ctx, "agent task cancellation failed", logging.WorkItemID, workItemID, logging.SessionID, sessionID, logging.TaskID, taskID, "error", taskErr)
	}
}

func cancelConversationTask(ctx context.Context, agentClient *a2aclient.Client, workItemID string, sessionID string, taskID a2a.TaskID) error {
	get := func() (*a2a.Task, error) {
		historyLength := 0
		task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: taskID, HistoryLength: &historyLength})
		if err != nil {
			return nil, fmt.Errorf("fetch task for cancellation: %w", err)
		}
		if err := cancellationIdentity(task, sessionID, taskID); err != nil {
			return nil, err
		}
		return task, nil
	}
	task, err := agentClient.CancelTask(ctx, &a2a.CancelTaskRequest{ID: taskID})
	if errors.Is(err, a2a.ErrTaskNotCancelable) {
		// Completion can race with the cancellation request. A refusal alone does
		// not establish that execution stopped, so verify the provider's state.
		current, checkErr := get()
		if checkErr != nil {
			return errors.Join(fmt.Errorf("cancel agent task: %w", err), checkErr)
		}
		if current.Status.State.Terminal() {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("cancel agent task: %w", err)
	}
	if err := cancellationIdentity(task, sessionID, taskID); err != nil {
		return err
	}
	if !task.Status.State.Terminal() {
		return fmt.Errorf("agent task remains active after cancellation: %s", task.Status.State)
	}
	slog.InfoContext(ctx, "agent task stopped", logging.WorkItemID, workItemID, logging.TaskID, taskID, logging.SessionID, sessionID)
	return nil
}

func cancellationIdentity(task *a2a.Task, sessionID string, taskID a2a.TaskID) error {
	if task == nil || task.ID != taskID || task.ContextID != sessionID {
		return fmt.Errorf("agent task identity mismatch during cancellation")
	}
	return nil
}
