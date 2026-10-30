package codevisit

import (
	"strings"
	"unicode/utf8"
)

// FormatCommitMessage retains an accepted agent's explanation in the Git body.
// Incoming instructions/feedback are not implicitly copied into this message.
func FormatCommitMessage(title, summary, feedback string) (string, error) {
	if err := ValidateCommitTitle(title); err != nil {
		return "", err
	}
	if strings.TrimSpace(summary) == "" {
		return "", &ValidationError{Message: "commit summary must be nonblank"}
	}
	message := strings.TrimSpace(title) + "\n\nSummary:\n" + strings.TrimSpace(summary)
	if strings.TrimSpace(feedback) != "" {
		message += "\n\nReview feedback:\n" + strings.TrimSpace(feedback)
	}
	if err := ValidateCommitMessage(message); err != nil {
		return "", err
	}
	return message, nil
}

// CommitTitleLimit bounds the agent-proposed subject independently of the body.
const CommitTitleLimit = 256

// ValidateCommitTitle checks the single-line subject returned by a code agent.
func ValidateCommitTitle(title string) error {
	if !utf8.ValidString(title) || strings.TrimSpace(title) == "" || len(title) > CommitTitleLimit || strings.ContainsAny(title, "\r\n\x00") {
		return &ValidationError{Message: "commit_title must be nonblank single-line UTF-8 text, at most 256 bytes, without NUL bytes"}
	}
	return nil
}
