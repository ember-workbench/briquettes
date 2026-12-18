package delegations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// EventID identifies a single durable expert response event.
type EventID string

// ExpertResponseEvent carries an authenticated status payload for a delegation.
type ExpertResponseEvent struct {
	DelegationID ID
	Payload      json.RawMessage
}

// StoredExpertResponseEvent includes the owning work item for transaction locking.
type StoredExpertResponseEvent struct {
	ExpertResponseEvent
	WorkItemID workitems.ID
}

// HandleExpertResponseEvent saves an event and schedules processing atomically.
// Duplicate deliveries and callbacks outside the open item are acknowledged.
func (s *Service) HandleExpertResponseEvent(ctx context.Context, id workitems.ID, e ExpertResponseEvent) error {
	if !id.Valid() || !e.DelegationID.Valid() {
		return apperr.ErrNotFound
	}
	if !json.Valid(e.Payload) {
		return apperr.ErrInvalid
	}
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if !open {
		return nil
	}
	eventID, err := s.deps.Repository.RecordExpertResponseEvent(ctx, id, e)
	if err != nil || eventID == "" {
		return err
	}
	if err := s.deps.Queue.Insert(ctx, jobs.ProcessExpertResponseEvent{EventID: string(eventID)}); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}

// ProcessExpertResponseEvent settles a saved callback and queues at most one
// foreman notification. A pending dispatch rolls back the marker for retry.
func (s *Service) ProcessExpertResponseEvent(ctx context.Context, job jobs.ProcessExpertResponseEvent) error {
	id := EventID(job.EventID)
	e, err := s.deps.Repository.GetExpertResponseEvent(ctx, id)
	if err != nil {
		return err
	}
	ctx = jobs.Context(ctx, string(e.WorkItemID))
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, e.WorkItemID)
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	fresh, err := s.deps.Repository.MarkExpertResponseEventProcessed(ctx, id)
	if err != nil || !fresh {
		return err
	}
	if open {
		if err := s.queueExpertNotification(ctx, id, e); err != nil {
			return err
		}
	}
	return s.deps.Transactions.Commit(ctx)
}

func (s *Service) queueExpertNotification(ctx context.Context, id EventID, e StoredExpertResponseEvent) error {
	ref, ready, err := s.deps.DecodeResponseWebhook(e.Payload)
	if err != nil {
		return fmt.Errorf("decode stored expert response %s: %w", id, err)
	}
	if !ready {
		return nil
	}
	t, err := s.deps.Repository.GetDelegation(ctx, e.WorkItemID, e.DelegationID)
	if err != nil {
		return err
	}
	if t.SessionID != ref.SessionID {
		return nil
	}
	if t.ProviderID == "" && t.Status == StatusPending {
		return jobs.RetryAfter(jobs.RetryInterval)
	}
	if t.ProviderID != ref.TaskID {
		return nil
	}
	return s.deps.Queue.Insert(ctx, jobs.NotifyForeman{
		WorkItemID: string(e.WorkItemID), DelegationID: string(e.DelegationID), EventID: string(id),
		ExpertID: t.ExpertID, Status: t.Status, Error: t.Error,
	})
}
