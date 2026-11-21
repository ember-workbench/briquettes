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
	return nil
}

// ValidateResponse requires a nonblank response handle; provider IDs are opaque.
func ValidateResponse(r ResponseRequest) error {
	if strings.TrimSpace(r.ResponseID) == "" || len(r.ResponseID) > responseIDLimit {
		return fmt.Errorf("response_id required: %w", workitems.ErrInvalid)
	}
	return nil
}
