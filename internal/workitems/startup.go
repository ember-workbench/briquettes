package workitems

import (
	"context"
	"errors"
	"time"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
)

const providerTimeout = 30 * time.Second
const openingMessagePrefix = "foreman-opening-"

var errStartupRejected = errors.New("foreman startup was rejected")
var errStartupUnconfirmed = errors.New("foreman startup was not confirmed")

// OpeningMessage delivers the saved description to the verified conversation.
type OpeningMessage struct {
	SessionID string
	MessageID string
	Text      string
}

// OpeningSender confirms that the provider accepted a task in the supplied session.
type OpeningSender interface {
	SendOpening(context.Context, OpeningMessage) error
}

// StartForeman resumes startup by work item ID. The job may retry an uncertain
// provider response with the same IDs. Each persisted write checks the item state.
func (s *Service) StartForeman(ctx context.Context, id string, lastAttempt bool) error {
	ctx = jobs.Context(ctx, id)
	unlock, err := s.deps.Locks.TryLock(ctx, id, jobs.DispatchLane)
	if err != nil {
		return err
	}
	defer unlock()

	itemID := ID(id)
	item, err := s.prepareForeman(ctx, itemID)
	if err == nil && !item.startupPending() {
		return nil
	}
	if err == nil {
		attempt, cancel := context.WithTimeout(ctx, providerTimeout)
		err = s.deps.Opening.SendOpening(attempt, OpeningMessage{
			SessionID: item.Foreman.SessionID, MessageID: openingMessagePrefix + id, Text: item.Description,
		})
		cancel()
		if err == nil {
			return s.saveStartupOutcome(ctx, itemID, startupAccepted, item.Foreman.SessionID)
		}
	}
	if ctx.Err() != nil {
		return jobs.RetryAfter(jobs.RetryInterval)
	}
	if lastAttempt || errors.Is(err, errStartupRejected) || errors.Is(err, apperr.ErrInvalid) {
		return s.saveStartupOutcome(ctx, itemID, startupFailed, "")
	}
	return errStartupUnconfirmed
}

func (s *Service) prepareForeman(ctx context.Context, id ID) (WorkItem, error) {
	item, err := s.updatePending(ctx, id, nil)
	if err != nil || !item.startupPending() || item.Foreman.SessionID != "" {
		return item, err
	}
	attempt, cancel := context.WithTimeout(ctx, providerTimeout)
	allocation, err := s.deps.Client.CreateSession(attempt, config.AgentRef{Name: item.Foreman.ExpertID}, string(id))
	cancel()
	if err != nil {
		return WorkItem{}, err
	}
	return s.updatePending(ctx, id, func(tx context.Context, item *WorkItem) error {
		if err := item.Foreman.Bind(allocation); err != nil {
			return errStartupRejected
		}
		return s.deps.Repository.UpdateSession(tx, id, item.Foreman)
	})
}

func (s *Service) saveStartupOutcome(ctx context.Context, id ID, event lifecycleEvent, session string) error {
	_, err := s.updatePending(ctx, id, func(tx context.Context, item *WorkItem) error {
		if event == startupAccepted && (session == "" || session != item.Foreman.SessionID) {
			return apperr.ErrInvalid
		}
		if err := item.transition(tx, event); err != nil {
			return err
		}
		return s.deps.Repository.UpdateStartup(tx, id, item.Status, item.StatusReason)
	})
	if err != nil {
		return jobs.RetryAfter(jobs.RetryInterval)
	}
	return nil
}

func (s *Service) updatePending(ctx context.Context, id ID, update func(context.Context, *WorkItem) error) (WorkItem, error) {
	tx, _, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return WorkItem{}, err
	}
	defer s.deps.Transactions.Rollback(tx)
	item, err := s.deps.Repository.GetReservation(tx, id)
	if err != nil || !item.startupPending() || update == nil {
		return item, err
	}
	if err := update(tx, &item); err != nil {
		return WorkItem{}, err
	}
	return item, s.deps.Transactions.Commit(tx)
}
