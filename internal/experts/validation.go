package experts

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// ValidateMessage requires an expert identifier and nonblank, bounded message content.
func ValidateMessage(r MessageRequest) error {
	if strings.TrimSpace(r.ExpertID) == "" {
		return fmt.Errorf("expert_id required: %w", workitems.ErrInvalid)
	}
	if strings.TrimSpace(r.Message) == "" || len(r.Message) > MessageLimit {
		return fmt.Errorf("message must be nonblank and bounded: %w", workitems.ErrInvalid)
	}
	if r.TaskID != "" && (strings.TrimSpace(r.TaskID) == "" || len(r.TaskID) > taskIDLimit) {
		return fmt.Errorf("invalid task_id: %w", workitems.ErrInvalid)
	}
	return nil
}

// ValidateResponse requires a nonblank task identifier; provider IDs are opaque.
func ValidateResponse(r ResponseRequest) error {
	if strings.TrimSpace(r.TaskID) == "" || len(r.TaskID) > taskIDLimit {
		return fmt.Errorf("task_id required: %w", workitems.ErrInvalid)
	}
	return nil
}
