package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// materialize rebuilds a private staging directory from an exact SHA. It must
// never receive an established visit workspace as its destination.
func (c *Client) materialize(ctx context.Context, candidate contracts.CandidateRef, destination string) error {
	if err := validateCandidate(candidate); err != nil {
		return err
	}
	if err := os.RemoveAll(destination); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	if _, err := c.git(ctx, filepath.Dir(destination), "init", "--", destination); err != nil {
		return err
	}
	if _, err := c.git(ctx, destination, "remote", "add", "origin", candidate.Repository); err != nil {
		return err
	}
	// Bound history retrieval while proving ancestry, never fetching the moving tip.
	for depth := InitialCandidateDepth; ; depth *= 2 {
		if _, err := c.git(ctx, destination, "fetch", "--depth="+strconv.Itoa(depth), "--no-tags", "--", "origin", candidate.Commit); err != nil {
			return err
		}
		if _, err := c.git(ctx, destination, "merge-base", "--is-ancestor", candidate.BaseCommit, candidate.Commit); err == nil {
			break
		} else if !gitExitCode(err, 1) && !gitExitCode(err, 128) {
			return err
		}
		if depth >= MaxCandidateDepth {
			return invalid("candidate baseline ancestry cannot be verified within %d commits", MaxCandidateDepth)
		}
	}
	_, err := c.git(ctx, destination, "checkout", "-B", candidate.WorkingBranch, candidate.Commit)
	return err
}

// Candidate history is shallow and expands only enough to verify its baseline.
const InitialCandidateDepth = 2
const MaxCandidateDepth = 4096
