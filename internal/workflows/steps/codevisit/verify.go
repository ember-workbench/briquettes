package codevisit

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/pkg/git"
)

// CurrentCandidate reads and verifies the checkout's current committed source.
// Dirty working-tree edits remain available to subsequent agent steps.
func (c *Client) CurrentCandidate(ctx context.Context, lease *workspace.Lease) (CandidateRef, error) {
	candidate, err := readCandidate(lease.Path())
	if err != nil {
		return candidate, err
	}
	return candidate, c.VerifyCheckout(ctx, candidate, lease)
}

// VerifyCheckout checks the pinned source while allowing partial agent edits.
func (c *Client) VerifyCheckout(ctx context.Context, expected CandidateRef, lease *workspace.Lease) error {
	if err := ValidateCandidate(expected); err != nil {
		return err
	}
	repo := lease.Path()
	saved, err := readCandidate(repo)
	if err != nil {
		return err
	}
	if saved != expected {
		return invalid("prepared source does not match supplied candidate")
	}
	state, err := readState(repo)
	if err != nil {
		return err
	}
	if err := checkCandidate(expected, state); err != nil {
		return err
	}
	origin, err := c.git(ctx, repo, "config", "--local", "--get", "remote.origin.url")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if err != nil || origin != expected.Repository {
		return invalid("checkout repository does not match its recorded identity")
	}
	head, err := c.git(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if _, err := c.git(ctx, repo, "merge-base", "--is-ancestor", expected.BaseCommit, head); err != nil {
		if gitExitCode(err, 1) {
			return invalid("checkout no longer contains its baseline")
		}
		return err
	}
	branch, err := c.git(ctx, repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if err != nil || branch != expected.WorkingBranch || head != expected.Commit {
		return invalid("checkout is not at the prepared source on its working branch")
	}
	return nil
}

// verifyCandidate prevents a successful coding result with dirty files or a different HEAD.
func (c *Client) verifyCandidate(ctx context.Context, candidate CandidateRef, lease *workspace.Lease) error {
	state, err := readState(lease.Path())
	if err != nil {
		return err
	}
	if err := checkCandidate(candidate, state); err != nil {
		return err
	}
	head, err := c.git(ctx, lease.Path(), "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	branch, err := c.git(ctx, lease.Path(), "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if head != candidate.Commit || branch != git.BranchRefPrefix+candidate.WorkingBranch {
		return invalid("workspace no longer matches committed candidate")
	}
	status, err := c.git(ctx, lease.Path(), "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if status != "" {
		return invalid("coding workspace has uncommitted changes")
	}
	return nil
}

func (c *Client) stageReady(ctx context.Context, stage string, source CandidateRef) bool {
	head, err := c.git(ctx, stage, "rev-parse", "HEAD")
	if err != nil || head != source.Commit {
		return false
	}
	branch, err := c.git(ctx, stage, "symbolic-ref", "--short", "HEAD")
	if err != nil || branch != source.WorkingBranch {
		return false
	}
	origin, err := c.git(ctx, stage, "config", "--local", "--get", "remote.origin.url")
	if err != nil || origin != source.Repository {
		return false
	}
	status, err := c.git(ctx, stage, "status", "--porcelain", "--untracked-files=all")
	return err == nil && status == ""
}
