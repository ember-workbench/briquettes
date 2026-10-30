package codevisit

import (
	"strings"
	"unicode/utf8"
)

// ValidationError distinguishes invalid Git input from operational failures.
// Execution adapters translate it into their transport's error representation.
type ValidationError struct{ Message string }

// Error returns the Git integration validation diagnostic.
func (e *ValidationError) Error() string { return e.Message }

// CommitMessageLimit bounds complete mechanically accepted messages.
const CommitMessageLimit = 34 * 1024

// ValidateCommitMessage validates the complete subject and body supplied to Git.
func ValidateCommitMessage(message string) error {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || len(message) > CommitMessageLimit || strings.ContainsRune(message, 0) {
		return &ValidationError{"commit_message must be nonblank UTF-8 text, at most 34 KiB, without NUL bytes"}
	}
	return nil
}
