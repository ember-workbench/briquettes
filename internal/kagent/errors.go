package kagent

import (
	"encoding/json"
	"errors"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/errordetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	notAcceptedReason       = "KAGENT_SEND_NOT_ACCEPTED"
	dispatchConflictMessage = "resource conflict"
)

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

// Transient reports gRPC failures that can be retried for idempotent operations.
func Transient(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Aborted:
		return true
	}
	return false
}
