package conversations

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	noticeLane      = "notice"
	noticeRetryMax  = 30 * time.Second
	providerTimeout = 30 * time.Second
)

// ForemanNotification supplies a status update to an existing conversation.
// MessageID correlates attempts but cannot guarantee provider deduplication.
type ForemanNotification struct{ WorkItemID, SessionID, MessageID, Message string }

// DeliveryClient sends foreman notices and cancels active conversations.
type DeliveryClient interface {
	NotificationRetryable(error) bool
	SendForemanNotification(context.Context, ForemanNotification) error
	CancelRequests(context.Context, string, string) error
}

// Assignments resolves notice destinations and cancellation targets.
type Assignments interface {
	GetOpenForemanSession(context.Context, workitems.ID) (string, error)
	ListSessions(context.Context, workitems.ID) ([]string, error)
}

// ExpertNotificationBuilder resolves an expert outcome to a stable notice.
type ExpertNotificationBuilder interface {
	BuildForemanNotification(context.Context, jobs.NotifyForeman) (string, string, error)
}

// SandboxNotificationBuilder resolves the current sandbox outcome to a stable notice.
type SandboxNotificationBuilder interface {
	BuildForemanNotification(context.Context, workitems.ID) (string, string, error)
}

// DeliveryDependencies supplies caller-owned dependencies for notification delivery and cancellation.
type DeliveryDependencies struct {
	Client      DeliveryClient
	Assignments Assignments
	Experts     ExpertNotificationBuilder
	Sandboxes   SandboxNotificationBuilder
	Locks       jobs.Locker
}

// Delivery coordinates background calls on assigned conversations.
type Delivery struct{ deps DeliveryDependencies }

// NewDelivery wires notification delivery and cancellation using the supplied dependencies.
func NewDelivery(deps DeliveryDependencies) *Delivery { return &Delivery{deps: deps} }

// NotifyForeman delivers one status update to the foreman while the item is open.
func (s *Delivery) NotifyForeman(ctx context.Context, n jobs.NotifyForeman, createdAt time.Time) error {
	ctx = jobs.Context(ctx, n.WorkItemID)
	unlock, err := s.deps.Locks.TryLock(ctx, n.WorkItemID, noticeLane)
	if err != nil {
		return err
	}
	defer unlock()
	session, err := s.deps.Assignments.GetOpenForemanSession(ctx, workitems.ID(n.WorkItemID))
	if err != nil || session == "" {
		return err
	}
	notice := ForemanNotification{WorkItemID: n.WorkItemID, SessionID: session}
	if n.DelegationID == "" {
		notice.MessageID, notice.Message, err = s.deps.Sandboxes.BuildForemanNotification(ctx, workitems.ID(n.WorkItemID))
	} else {
		notice.MessageID, notice.Message, err = s.deps.Experts.BuildForemanNotification(ctx, n)
	}
	if err != nil || notice.MessageID == "" {
		return err
	}
	send, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	err = s.deps.Client.SendForemanNotification(send, notice)
	if err != nil {
		if s.deps.Client.NotificationRetryable(err) {
			return jobs.RetryAfter(jobs.Backoff(time.Since(createdAt), noticeRetryMax))
		}
		slog.WarnContext(ctx, "foreman notification rejected", "message_id", notice.MessageID, "error", err)
	}
	return nil
}

const (
	cancellationConversationTimeout = time.Minute
	cancellationMaxAttempts         = 3
)

// CancelConversations stops outstanding conversations after closure.
func (s *Delivery) CancelConversations(ctx context.Context, id string) error {
	ctx = jobs.Context(ctx, id)
	// Admission is closed. Drain each in-flight provider call before sweeping sessions.
	for _, lane := range []string{jobs.DispatchLane, noticeLane} {
		unlock, err := s.deps.Locks.TryLock(ctx, id, lane)
		if err != nil {
			return err
		}
		unlock()
	}
	sessions, err := s.deps.Assignments.ListSessions(ctx, workitems.ID(id))
	if err != nil {
		return err
	}
	var group sync.WaitGroup
	cancelSession := func(session string) {
		group.Go(func() {
			timeout, cancel := context.WithTimeout(ctx, cancellationConversationTimeout)
			defer cancel()
			var err error
			for attempt := 1; attempt <= cancellationMaxAttempts; attempt++ {
				call, stop := context.WithTimeout(timeout, providerTimeout)
				err = s.deps.Client.CancelRequests(call, id, session)
				stop()
				if err == nil {
					return
				}
				if timeout.Err() != nil || attempt == cancellationMaxAttempts {
					break
				}
				select {
				case <-timeout.Done():
				case <-time.After(jobs.RetryInterval):
				}
			}
			slog.ErrorContext(ctx, "conversation cancellation failed", "session_id", session, "error", err)
		})
	}
	for _, session := range sessions {
		cancelSession(session)
	}
	group.Wait()
	return ctx.Err()
}
