package contracts

import (
	"encoding/hex"
	"net/url"
	"strings"
	"unicode/utf8"
)

// GitValidationError distinguishes invalid Git input from operational failures.
// Execution adapters translate it into their transport's error representation.
type GitValidationError struct{ Message string }

func (e *GitValidationError) Error() string { return e.Message }

// GitValidationErrorType is the stable activity error category for invalid Git input.
const GitValidationErrorType = "InvalidGitOperation"

// ValidateCommitMessage accepts the same text from agents and mechanical commits.
func ValidateCommitMessage(message string) error {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || len(message) > CommitMessageLimit || strings.ContainsRune(message, 0) {
		return &GitValidationError{"commit_message must be nonblank UTF-8 text, at most 8 KiB, without NUL bytes"}
	}
	return nil
}

// ValidGitCommit accepts exact lowercase SHA-1 and SHA-256 object IDs.
func ValidGitCommit(value string) bool {
	if len(value) != GitSHA1HexLength && len(value) != GitSHA256HexLength {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

// ValidGitHubCommit preserves GitHub's exact 40-hex SHA input contract.
func ValidGitHubCommit(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil && len(value) == GitSHA1HexLength
}

// ParseGitHubURL checks the shared host, transport, and credential policy.
// Callers apply their own path, query, and fragment requirements.
func ParseGitHubURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil {
		return nil, &GitValidationError{"expected a GitHub HTTPS URL without credentials"}
	}
	return u, nil
}

// GitHubRepositoryName extracts the owner/repository used by PR and CI endpoints.
func GitHubRepositoryName(value string) (string, error) {
	u, err := ParseGitHubURL(value)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	parts := strings.Split(name, "/")
	if u.RawQuery != "" || u.Fragment != "" || len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(name, "%?#\\") {
		return "", &GitValidationError{"invalid GitHub repository"}
	}
	return name, nil
}
