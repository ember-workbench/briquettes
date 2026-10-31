package implement

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// SummaryLimit bounds the accepted summary in bytes.
const SummaryLimit = 16 * 1024

// ResponseLimit bounds the encoded agent response in bytes.
const ResponseLimit = 1024 * 1024

// DecodeResponse strictly decodes a bounded agent answer, rejecting unknown fields and trailing data.
func DecodeResponse(text string, out any) error {
	if len(text) > ResponseLimit {
		return fmt.Errorf("agent response exceeds 1 MiB; publish large content as artifacts")
	}
	if err := steps.Decode(json.RawMessage(text), out); err != nil {
		return fmt.Errorf("invalid agent response: %w", err)
	}
	return nil
}

// ValidateCode requires an explicitly allowed response outcome code.
func ValidateCode(code string, allowed ...string) error {
	for _, value := range allowed {
		if code == value {
			return nil
		}
	}
	return fmt.Errorf("invalid agent response code %q", code)
}

// ValidateSummary requires a nonblank summary within the owner-defined size limit.
func ValidateSummary(summary string) error {
	if strings.TrimSpace(summary) == "" || len(summary) > SummaryLimit {
		return fmt.Errorf("agent needs a nonblank summary within %d bytes", SummaryLimit)
	}
	return nil
}
