package gitops

import (
	"encoding/hex"
	"net/url"
	"strings"
	"unicode/utf8"
)

// ValidationError distinguishes invalid Git input from operational failures.
// Execution adapters translate it into their transport's error representation.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// ValidationErrorType is the stable activity error category for invalid Git input.
const ValidationErrorType = "InvalidGitOperation"

// CommitMessageLimit bounds agent-proposed and mechanically accepted messages.
const CommitMessageLimit = 8 * 1024

// ValidateCommitMessage accepts the same text from agents and mechanical commits.
func ValidateCommitMessage(message string) error {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || len(message) > CommitMessageLimit || strings.ContainsRune(message, 0) {
		return &ValidationError{"commit_message must be nonblank UTF-8 text, at most 8 KiB, without NUL bytes"}
	}
	return nil
}

// ValidCommit accepts exact lowercase SHA-1 and SHA-256 object IDs.
func ValidCommit(value string) bool {
	if len(value) != SHA1HexLength && len(value) != SHA256HexLength {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

// ValidGitHubCommit preserves GitHub's exact 40-hex SHA input contract.
func ValidGitHubCommit(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil && len(value) == SHA1HexLength
}

// ParseGitHubURL checks the shared host, transport, and credential policy.
// Callers apply their own path, query, and fragment requirements.
func ParseGitHubURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil {
		return nil, &ValidationError{"expected a GitHub HTTPS URL without credentials"}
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
		return "", &ValidationError{"invalid GitHub repository"}
	}
	return name, nil
}

// ValidBranch mirrors Git's branch-ref restrictions without invoking a process
// while loading workflow configuration.
func ValidBranch(value string) bool {
	if value == "" || value == "HEAD" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") || strings.Contains(value, "@{") || strings.Contains(value, "//") {
		return false
	}
	for _, r := range value {
		if r <= 32 || r == 127 || strings.ContainsRune(`~^:?*[\`, r) {
			return false
		}
	}
	for _, part := range strings.Split(value, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

const (
	BranchRefPrefix = "refs/heads/"
	SHA1HexLength   = 40
	SHA256HexLength = 64
)
