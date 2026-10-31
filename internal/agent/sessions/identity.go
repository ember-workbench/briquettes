// Package sessions stores worker-owned native conversation identity.
// Its caller serializes access and owns the lifetime of writable subprocesses.
package sessions

import (
	"fmt"

	"github.com/google/uuid"
)

const (
	Fresh  = "fresh"
	Resume = "resume"
)

type manifest struct {
	Identity string `json:"identity"`
	NativeID string `json:"native_id,omitempty"`
}

// ValidateNativeID accepts the canonical UUID emitted by supported native CLIs.
func ValidateNativeID(id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		return fmt.Errorf("invalid native conversation identity")
	}
	return nil
}
