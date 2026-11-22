package kagent

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

const responseWebhookPath = "/api/work-items/%s/requests/%s/responses"

// ResponseWebhooks builds per-request destinations for kagent response webhooks.
type ResponseWebhooks struct {
	base url.URL
}

// NewResponseWebhooks validates the Briquettes origin reachable from kagent.
func NewResponseWebhooks(baseURL string) (*ResponseWebhooks, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("webhook base must be an HTTP(S) origin")
	}
	return &ResponseWebhooks{base: *u}, nil
}

// URL returns the webhook destination for an expert request on a work item.
func (c *ResponseWebhooks) URL(itemID, requestID string) string {
	u := c.base
	u.Path = fmt.Sprintf(responseWebhookPath, itemID, requestID)
	return u.String()
}

// DecodeResponseWebhook extracts task identities from an A2A status event.
// Ready includes terminal and action-required states. Answers are read separately.
func DecodeResponseWebhook(body []byte) (ref TaskRef, ready bool, err error) {
	var event a2a.StreamResponse
	if err := json.Unmarshal(body, &event); err != nil {
		return TaskRef{}, false, fmt.Errorf("decode expert status: %w", err)
	}

	var state a2a.TaskState
	switch value := event.Event.(type) {
	case *a2a.TaskStatusUpdateEvent:
		ref = TaskRef{TaskID: string(value.TaskID), SessionID: value.ContextID}
		state = value.Status.State
	case *a2a.Task:
		ref = TaskRef{TaskID: string(value.ID), SessionID: value.ContextID}
		state = value.Status.State
	case *a2a.TaskArtifactUpdateEvent:
		return TaskRef{}, false, nil
	default:
		return TaskRef{}, false, fmt.Errorf("missing expert task status")
	}
	if ref.TaskID == "" || ref.SessionID == "" {
		return TaskRef{}, false, fmt.Errorf("missing expert task status")
	}
	ready = state.Terminal() || state == a2a.TaskStateInputRequired || state == a2a.TaskStateAuthRequired
	return ref, ready, nil
}
