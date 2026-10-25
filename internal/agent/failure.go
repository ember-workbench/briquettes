package agent

import (
	"fmt"
	"slices"
	"strings"

	"go.temporal.io/sdk/temporal"
)

// resolveResponseCode preserves older answers that predate explicit codes while
// rejecting codes outside the selected contract. Failures are never graph routes.
func resolveResponseCode(code, fallback string, normal ...string) (string, error) {
	if code == "" {
		code = fallback
	}
	if isFailureCode(code) || slices.Contains(normal, code) {
		return code, nil
	}
	return "", fmt.Errorf("invalid agent response code %q", code)
}

func isFailureCode(code string) bool {
	return code == OutcomeBlocked || code == OutcomeFailed
}

func validateSummary(summary string) error {
	if strings.TrimSpace(summary) == "" || len(summary) > SummaryLimit {
		return fmt.Errorf("agent needs a nonblank summary within %d bytes", SummaryLimit)
	}
	return nil
}

// FailureDetails retains the agent's accepted explanation across Temporal's
// error boundary. The same receipt must reproduce this error after a lost reply.
type FailureDetails struct {
	Code    string `json:"code"`
	Summary string `json:"summary"`
}

func agentResultError(outcome, summary string) error {
	if !isFailureCode(outcome) {
		return nil
	}
	return temporal.NewNonRetryableApplicationError(
		fmt.Sprintf("agent %s: %s", outcome, summary), AgentFailureErrorType, nil,
		FailureDetails{Code: outcome, Summary: summary},
	)
}
