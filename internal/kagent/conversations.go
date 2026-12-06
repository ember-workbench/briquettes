package kagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/errordetails"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
)

const (
	notAcceptedReason       = "KAGENT_SEND_NOT_ACCEPTED"
	dispatchConflictMessage = "resource conflict"
	// conversationSpeakerKey records authorship independently of the A2A input role.
	conversationSpeakerKey = "briquettes/speaker"
)

// ConversationNotice supplies factual information to an existing conversation.
// MessageID correlates the send; it is not a continuation idempotency guarantee.
type ConversationNotice struct{ WorkItemID, SessionID, MessageID, Message string }

// NotAccepted identifies an upstream guarantee that retrying a send is safe.
func NotAccepted(err error) bool {
	var e *a2a.Error
	if !errors.As(err, &e) || !errors.Is(err, a2a.ErrUnsupportedOperation) {
		return false
	}
	for _, d := range e.TypedDetails {
		if d == nil || d.TypeURL != errordetails.ErrorInfoType {
			continue
		}
		body, marshalErr := json.Marshal(d.Value)
		if marshalErr != nil {
			continue
		}
		var info struct {
			Domain   string            `json:"domain"`
			Metadata map[string]string `json:"metadata"`
		}
		if json.Unmarshal(body, &info) == nil && info.Domain == a2a.ProtocolDomain && info.Metadata["reason"] == notAcceptedReason {
			return true
		}
	}
	return false
}

// DispatchBusy reports a provider rejection that permits another dispatch attempt.
func DispatchBusy(err error) bool {
	var e *a2a.Error
	return NotAccepted(err) || (errors.As(err, &e) && errors.Is(err, a2a.ErrUnsupportedOperation) && e.Message == dispatchConflictMessage)
}

// DispatchRejected reports an explicit protocol rejection before acceptance.
func DispatchRejected(err error) bool {
	return errors.Is(err, a2a.ErrInvalidRequest) || errors.Is(err, a2a.ErrInvalidParams) ||
		errors.Is(err, a2a.ErrUnsupportedOperation) || errors.Is(err, a2a.ErrPushNotificationNotSupported) ||
		errors.Is(err, a2a.ErrTaskNotFound) || errors.Is(err, a2a.ErrUnauthenticated) || errors.Is(err, a2a.ErrUnauthorized)
}

// NoticeRetryable reports whether an opening-message notice can be retried
// with the same ID and content. The SDK can map a lost send response to
// ErrInternalError. Kagent deduplicates opening messages by ID in the session.
func NoticeRetryable(err error) bool {
	return DispatchBusy(err) || RetryableLifecycle(err) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, a2a.ErrInternalError)
}

// CreateExpertSession creates a continuing expert conversation before its first dispatch.
// Equal request IDs and inputs permit idempotent recovery of an uncertain creation.
func (c *Client) CreateExpertSession(ctx context.Context, target config.AgentRef, requestID string) (string, error) {
	v, err := c.api.Session.CreateSession(ctx, &apiv1.CreateSessionRequest{RequestId: requestID, Agent: &apiv1.ResourceReference{Namespace: target.Namespace, Name: target.Name}})
	if err != nil {
		return "", err
	}
	if v.GetSession().GetId() == "" {
		return "", fmt.Errorf("session creation returned no identity")
	}
	return v.GetSession().GetId(), nil
}

// NotifyConversation submits a message into the supplied existing session, once.
// It returns after task acceptance, not after the foreman finishes its next turn.
// Authorship metadata identifies the input as a system notice in transcript reads.
func (c *Client) NotifyConversation(ctx context.Context, r ConversationNotice) (TaskRef, error) {
	a, err := c.gateway.A2A.ForSession(ctx, r.SessionID)
	if err != nil {
		return TaskRef{}, err
	}
	defer a.Destroy()
	m := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(r.Message))
	m.Metadata = map[string]any{conversationSpeakerKey: conversations.SpeakerSystem}
	m.ID = r.MessageID
	m.ContextID = r.SessionID
	v, err := a.SendMessage(ctx, &a2a.SendMessageRequest{Message: m, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	if err != nil {
		return TaskRef{}, err
	}
	task, ok := v.(*a2a.Task)
	if !ok || task.ID == "" || task.ContextID != r.SessionID {
		return TaskRef{}, fmt.Errorf("notification returned invalid conversation reference")
	}
	return TaskRef{TaskID: string(task.ID), SessionID: task.ContextID}, nil
}
