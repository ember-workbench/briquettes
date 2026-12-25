package delegations

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"text/template"
	"time"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Sessions allocates the conversation for a newly contacted expert.
type Sessions interface {
	CreateSession(context.Context, config.AgentRef, string) (workitems.Allocation, error)
}

// Client sends expert messages and reads their provider tasks.
type Client interface {
	Task(context.Context, TaskRequest) (TaskSnapshot, error)
	Send(context.Context, SendRequest) (TaskRef, error)
	DispatchBusy(error) bool
	DispatchRejected(error) bool
}

// Dependencies supplies caller-owned dependencies for expert dispatch and response handling.
type Dependencies struct {
	DecodeResponseWebhook func([]byte) (TaskRef, bool, error)
	Transactions          Transactions
	Queue                 jobs.Scheduler
	Teams                 Assignments
	Binder                Binder
	Client                Client
	Sessions              Sessions
	Repository            Repository
	Locks                 jobs.Locker
	WebhookURL            func(string, string) string
}

// Service manages delegation, ordered delivery and expert responses.
type Service struct{ deps Dependencies }

// NewService wires expert dispatch and response handling using the supplied dependencies.
func NewService(deps Dependencies) *Service { return &Service{deps: deps} }

const (
	providerTimeout        = 30 * time.Second
	busyDispatchMessage    = "The destination conversation is busy. This message was not accepted; try again when the conversation is available."
	expertDispatchAttempts = 3
)

const responseNoticeKey = "response-notice"

//go:embed prompts/response-notice.txt
var responseNoticeText string

var responseNoticeTemplate = template.Must(template.New(responseNoticeKey).Parse(responseNoticeText))

// SendExpertMessage records one delegation or continuation together with its delivery job.
func (s *Service) SendExpertMessage(ctx context.Context, id workitems.ID, r MessageRequest) (ID, error) {
	if err := ValidateMessage(r); err != nil {
		return "", err
	}
	d := jobs.Dispatch{ItemID: string(id), ExpertID: r.ExpertID, MessageID: uuid.NewString(), DelegationID: string(r.DelegationID), Message: r.Message}
	if d.DelegationID == "" {
		d.DelegationID = string(NewID())
		d.MessageID = d.DelegationID
	}
	if err := s.submit(ctx, d); err != nil {
		return "", err
	}
	return ID(d.DelegationID), nil
}

func (s *Service) submit(ctx context.Context, d jobs.Dispatch) error {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, workitems.ID(d.ItemID))
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if !open {
		return apperr.ErrInvalid
	}
	if err := s.deps.Teams.AuthorizeForeman(ctx, workitems.ID(d.ItemID)); err != nil {
		return err
	}
	if d.MessageID == d.DelegationID {
		if err := s.deps.Repository.CreateDelegation(ctx, workitems.ID(d.ItemID), ID(d.DelegationID), d.ExpertID); err != nil {
			return err
		}
	} else {
		original, err := s.deps.Repository.GetDelegation(ctx, workitems.ID(d.ItemID), ID(d.DelegationID))
		if err != nil {
			return err
		}
		if !original.CanContinue(d.ExpertID) {
			return apperr.ErrInvalid
		}
	}
	if err := s.deps.Repository.CreateDispatch(ctx, workitems.ID(d.ItemID), ID(d.DelegationID), d.MessageID, d.ExpertID); err != nil {
		return err
	}
	if err := s.deps.Queue.Insert(ctx, d); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}

// GetExpertResponse reads the provider answer once delivery has been acknowledged.
func (s *Service) GetExpertResponse(ctx context.Context, id workitems.ID, r ResponseRequest) (Response, error) {
	if err := ValidateResponse(r); err != nil {
		return Response{}, err
	}
	if err := s.deps.Teams.AuthorizeForeman(ctx, id); err != nil {
		return Response{}, err
	}
	delegation, err := s.deps.Repository.GetDelegation(ctx, id, r.DelegationID)
	if err != nil {
		return Response{}, err
	}
	if delegation.ProviderID == "" {
		return Response{Status: delegation.Status, Error: delegation.Error}, nil
	}
	snapshot, err := s.deps.Client.Task(ctx, TaskRequest{
		Target: config.AgentRef{Name: delegation.ExpertID}, WorkItemID: string(id),
		Ref: TaskRef{TaskID: delegation.ProviderID, SessionID: delegation.SessionID},
	})
	if err != nil {
		return Response{}, fmt.Errorf("%w: %w", apperr.ErrUnavailable, err)
	}
	return Response{Status: snapshot.Status, Response: string(snapshot.Result)}, nil
}

// Dispatch sends an expert message in submission order.
func (s *Service) Dispatch(ctx context.Context, d jobs.Dispatch) error {
	ctx = jobs.Context(ctx, d.ItemID)
	unlock, err := s.deps.Locks.TryLock(ctx, d.ItemID, jobs.DispatchLane)
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := s.deps.Repository.GetDispatch(ctx, d)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !pending.Next {
		return jobs.RetryAfter(jobs.RetryInterval)
	}
	target := config.AgentRef{Name: d.ExpertID}
	session := pending.Session
	var allocation *workitems.Allocation
	finish := func(t Delegation) error { return s.finishDispatch(ctx, d, t) }
	outcome := Delegation{ExpertID: d.ExpertID, Status: StatusDispatchUnconfirmed}
	// A prior worker crossed the send boundary. It may have lost the acknowledgement.
	if pending.Sending {
		return finish(outcome)
	}
	if !pending.Open {
		outcome.Status = StatusCanceled
		return finish(outcome)
	}
	if session == "" {
		attempt, cancel := context.WithTimeout(ctx, providerTimeout)
		created, err := s.deps.Sessions.CreateSession(attempt, target, d.ItemID+"/"+d.ExpertID)
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "expert session unavailable", "error", err)
			outcome.Status = StatusFailed
			return finish(outcome)
		}
		session = created.SessionID
		allocation = &created
	}
	request := SendRequest{WorkItemID: d.ItemID, Target: target, MessageID: d.MessageID, DelegationID: d.DelegationID, Message: d.Message, SessionID: session}
	if d.DelegationID != d.MessageID {
		request.TaskID = pending.ProviderID
	}
	if s.deps.WebhookURL != nil {
		request.ResponseWebhookURL = s.deps.WebhookURL(d.ItemID, d.DelegationID)
	}
	outcome, err = s.sendDispatch(ctx, d, request, allocation)
	if err != nil {
		return err
	}
	return finish(outcome)
}

func (s *Service) sendDispatch(ctx context.Context, d jobs.Dispatch, request SendRequest, allocation *workitems.Allocation) (Delegation, error) {
	for attempt := 1; ; attempt++ {
		open, err := s.markDispatch(ctx, d, allocation, true)
		if errors.Is(err, workitems.ErrSessionIdentity) {
			slog.WarnContext(ctx, "expert session identity rejected", "delegation_id", d.DelegationID)
			return Delegation{ExpertID: d.ExpertID, Status: StatusFailed}, nil
		}
		if err != nil {
			return Delegation{}, err
		}
		if !open {
			return Delegation{ExpertID: d.ExpertID, Status: StatusCanceled}, nil
		}
		allocation = nil

		send, cancel := context.WithTimeout(ctx, providerTimeout)
		ref, err := s.deps.Client.Send(send, request)
		cancel()
		outcome, busy := s.dispatchOutcome(d.ExpertID, request.SessionID, ref, err)
		if busy && attempt < expertDispatchAttempts {
			if err := s.waitForDispatchRetry(ctx, d); err != nil {
				return Delegation{}, err
			}
			continue
		}
		if err != nil {
			slog.WarnContext(ctx, "expert dispatch failed", "delegation_id", d.DelegationID, "error", err)
		}
		return outcome, nil
	}
}

func (s *Service) dispatchOutcome(expertID, session string, ref TaskRef, err error) (Delegation, bool) {
	outcome := Delegation{ExpertID: expertID, Status: StatusDispatchUnconfirmed}
	switch {
	case err == nil && ref.SessionID == session && ref.TaskID != "":
		outcome.Status, outcome.ProviderID = StatusPending, ref.TaskID
	case s.deps.Client.DispatchBusy(err):
		outcome.Status, outcome.Error = StatusFailed, busyDispatchMessage
		return outcome, true
	case s.deps.Client.DispatchRejected(err):
		outcome.Status = StatusFailed
	}
	return outcome, false
}

func (s *Service) waitForDispatchRetry(ctx context.Context, d jobs.Dispatch) error {
	if _, err := s.markDispatch(ctx, d, nil, false); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(jobs.RetryInterval):
		return nil
	}
}

// A closed item cannot begin a send. A rejected send can still clear its marker.
func (s *Service) markDispatch(ctx context.Context, d jobs.Dispatch, allocation *workitems.Allocation, sending bool) (bool, error) {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, workitems.ID(d.ItemID))
	if err != nil {
		return false, err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if sending && !open {
		return false, nil
	}
	if sending && allocation != nil {
		if err := s.deps.Binder.BindExpert(ctx, workitems.ID(d.ItemID), *allocation, d.ExpertID); err != nil {
			return false, err
		}
	}
	if err := s.deps.Repository.UpdateDispatchSending(ctx, workitems.ID(d.ItemID), ID(d.DelegationID), d.MessageID, sending); err != nil {
		return false, err
	}
	return open, s.deps.Transactions.Commit(ctx)
}

func (s *Service) finishDispatch(ctx context.Context, d jobs.Dispatch, t Delegation) error {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, workitems.ID(d.ItemID))
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	removed, err := s.deps.Repository.DeleteDispatch(ctx, workitems.ID(d.ItemID), ID(d.DelegationID), d.MessageID)
	if err != nil || !removed {
		return err
	}
	if d.DelegationID == d.MessageID {
		if err := s.deps.Repository.UpdateDelegationStatus(ctx, workitems.ID(d.ItemID), ID(d.DelegationID), t); err != nil {
			return err
		}
	}
	if !open || t.Status == StatusPending {
		return s.deps.Transactions.Commit(ctx)
	}
	if err := s.deps.Queue.Insert(ctx, jobs.NotifyForeman{WorkItemID: d.ItemID, DelegationID: d.DelegationID, EventID: d.MessageID, ExpertID: t.ExpertID, Status: t.Status, Error: t.Error}); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}

// BuildForemanNotification renders a settled outcome with a stable delivery ID.
func (s *Service) BuildForemanNotification(_ context.Context, n jobs.NotifyForeman) (messageID, message string, err error) {
	message, err = responseNotice(n)
	return n.DelegationID + "/" + responseNoticeKey + "/" + n.EventID, message, err
}

func responseNotice(n jobs.NotifyForeman) (string, error) {
	var body bytes.Buffer

	err := responseNoticeTemplate.Execute(&body, struct {
		ExpertID            string
		DelegationID        string
		Failed, Unconfirmed bool
		Error               string
	}{n.ExpertID, n.DelegationID, n.Status == StatusFailed, n.Status == StatusDispatchUnconfirmed, n.Error})
	return body.String(), err
}
