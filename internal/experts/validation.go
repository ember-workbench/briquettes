package experts

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// ValidateMessage requires nonblank, bounded message content.
func ValidateMessage(r MessageRequest) error {
	if strings.TrimSpace(r.Message) == "" || len(r.Message) > MessageLimit {
		return fmt.Errorf("message must be nonblank and bounded: %w", workitems.ErrInvalid)
	}
	if r.RequestID != "" && (strings.TrimSpace(r.RequestID) == "" || len(r.RequestID) > requestIDLimit) {
		return fmt.Errorf("invalid request_id: %w", workitems.ErrInvalid)
	}
	return nil
}

// ValidateResponse requires a nonblank response handle; provider IDs are opaque.
func ValidateResponse(r ResponseRequest) error {
	if strings.TrimSpace(r.RequestID) == "" || len(r.RequestID) > requestIDLimit {
		return fmt.Errorf("request_id required: %w", workitems.ErrInvalid)
	}
	return nil
}
