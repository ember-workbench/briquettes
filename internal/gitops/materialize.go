package gitops

import (
	"context"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

var commitPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

// Materialize replaces only the supplied candidate checkout, fetches by SHA, and
// checks baseline ancestry. Its caller keeps persistent review notes outside that
// disposable destination; no producer workspace path is needed.
func (a *Activities) materialize(ctx context.Context, candidate contracts.CandidateRef, destination string) error {
	if err := validateCandidate(candidate); err != nil {
		return err
	}
	if err := os.RemoveAll(destination); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	if _, err := a.git(ctx, filepath.Dir(destination), nil, "init", "--", destination); err != nil {
		return err
	}
	if _, err := a.git(ctx, destination, nil, "remote", "add", "origin", candidate.Repository); err != nil {
		return err
	}
	// Fetch by SHA, never a moving branch tip. Publishing is a separate activity.
	if _, err := a.git(ctx, destination, nil, "fetch", "--no-tags", "--", "origin", candidate.Commit); err != nil {
		return err
	}
	if _, err := a.git(ctx, destination, nil, "merge-base", "--is-ancestor", candidate.BaseCommit, candidate.Commit); err != nil {
		return err
	}
	_, err := a.git(ctx, destination, nil, "checkout", "--detach", candidate.Commit)
	return err
}

func validateCandidate(candidate contracts.CandidateRef) error {
	if err := validateRepository(candidate.Repository); err != nil {
		return err
	}
	if !commitPattern.MatchString(candidate.Commit) || !commitPattern.MatchString(candidate.BaseCommit) {
		return invalid("invalid candidate commit or baseline")
	}
	return nil
}
