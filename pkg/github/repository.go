// Package github validates GitHub repository identifiers independently of workflow execution.
package github

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/pkg/git"
)

const (
	urlSchemeHTTPS                  = "https"
	repositoryHost                  = "github.com"
	gitRepositorySuffix             = ".git"
	repositoryPathParts             = 2
	invalidRepositoryNameCharacters = "%?#\\"
)

// ValidCommit preserves GitHub's exact 40-hex SHA input contract.
func ValidCommit(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil && len(value) == git.SHA1HexLength
}

// ParseURL checks the shared host, transport, and credential policy.
// Callers apply their own path, query, and fragment requirements.
func ParseURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != urlSchemeHTTPS || u.Host != repositoryHost || u.User != nil {
		return nil, fmt.Errorf("expected a GitHub HTTPS URL without credentials")
	}
	return u, nil
}

// RepositoryName extracts the owner/repository used by PR and CI endpoints.
func RepositoryName(value string) (string, error) {
	u, err := ParseURL(value)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(strings.Trim(u.Path, "/"), gitRepositorySuffix)
	parts := strings.Split(name, "/")
	if u.RawQuery != "" || u.Fragment != "" || len(parts) != repositoryPathParts || parts[0] == "" || parts[1] == "" || strings.ContainsAny(name, invalidRepositoryNameCharacters) {
		return "", fmt.Errorf("invalid GitHub repository")
	}
	return name, nil
}
