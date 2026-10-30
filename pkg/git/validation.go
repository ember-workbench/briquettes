package git

import (
	"encoding/hex"
	"strings"
)

const (
	// BranchRefPrefix prefixes a local Git branch reference.
	BranchRefPrefix = "refs/heads/"
	// SHA1HexLength is the hexadecimal width of a SHA-1 Git object ID.
	SHA1HexLength = 40
	// SHA256HexLength is the hexadecimal width of a SHA-256 Git object ID.
	SHA256HexLength = 64
)

// ValidCommit accepts exact lowercase SHA-1 and SHA-256 object IDs.
func ValidCommit(value string) bool {
	if len(value) != SHA1HexLength && len(value) != SHA256HexLength {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

// ValidBranch checks branch-ref restrictions without invoking Git.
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
