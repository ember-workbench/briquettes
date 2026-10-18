package gitops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

var commitPattern = regexp.MustCompile(fmt.Sprintf(`^(?:[a-f0-9]{%d}|[a-f0-9]{%d})$`, contracts.GitSHA1HexLength, contracts.GitSHA256HexLength))

// materialize rebuilds a private staging directory from an exact SHA. It must
// never receive an established visit workspace as its destination.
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
	// Bound history retrieval while proving ancestry, never fetching the moving tip.
	for depth := InitialCandidateDepth; ; depth *= 2 {
		if _, err := a.git(ctx, destination, nil, "fetch", "--depth="+strconv.Itoa(depth), "--no-tags", "--", "origin", candidate.Commit); err != nil {
			return err
		}
		if _, err := a.git(ctx, destination, nil, "merge-base", "--is-ancestor", candidate.BaseCommit, candidate.Commit); err == nil {
			break
		} else if !gitExitCode(err, 1) && !gitExitCode(err, 128) {
			return err
		}
		if depth >= MaxCandidateDepth {
			return invalid("candidate baseline ancestry cannot be verified within %d commits", MaxCandidateDepth)
		}
	}
	_, err := a.git(ctx, destination, nil, "checkout", "-B", candidate.WorkingBranch, candidate.Commit)
	return err
}

// Candidate history is shallow and expands only enough to verify its baseline.
const InitialCandidateDepth = 2
const MaxCandidateDepth = 4096

func validateCandidate(candidate contracts.CandidateRef) error {
	if !contracts.ValidBranch(candidate.WorkingBranch) {
		return invalid("invalid candidate working branch")
	}
	if err := validateRepository(candidate.Repository); err != nil {
		return err
	}
	if !commitPattern.MatchString(candidate.Commit) || !commitPattern.MatchString(candidate.BaseCommit) {
		return invalid("invalid candidate commit or baseline")
	}
	return nil
}
