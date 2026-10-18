package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// commit recovers the accepted commit intent before advancing the working branch.
func (c *Client) commit(ctx context.Context, input contracts.CommitInput, lease *workspace.Lease) (contracts.CommitResult, error) {
	var result contracts.CommitResult
	if err := contracts.ValidateCommitMessage(input.CommitMessage); err != nil {
		return result, invalid("%v", err)
	}
	repo := lease.Path()
	state, err := readState(repo)
	if err != nil {
		return result, err
	}
	branch, err := c.git(ctx, repo, "symbolic-ref", "HEAD")
	if err != nil {
		return result, err
	}
	if branch != contracts.GitBranchRefPrefix+state.WorkingBranch {
		return result, invalid("working branch changed")
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	intentPath := filepath.Join(lease.Dir(), intentsDirectory, commitIntentScope, fmt.Sprintf("%s-%d.json", input.StepID, input.Visit))
	intent, found, err := readCommitIntent(intentPath, digest)
	if err != nil {
		return result, err
	}
	if !found {
		parent, err := c.git(ctx, repo, "rev-parse", "HEAD")
		if err != nil {
			return result, err
		}
		// Rebuild the index from the parent, respecting normal Git ignore behavior.
		if _, err := c.git(ctx, repo, "read-tree", parent); err != nil {
			return result, err
		}
		if _, err := c.git(ctx, repo, "add", "-A", "--", "."); err != nil {
			return result, err
		}
		tree, err := c.git(ctx, repo, "write-tree")
		if err != nil {
			return result, err
		}
		message, err := os.CreateTemp(lease.Dir(), commitMessagePattern)
		if err != nil {
			return result, err
		}
		defer os.Remove(message.Name())
		if _, err := message.WriteString(input.CommitMessage); err != nil {
			message.Close()
			return result, err
		}
		if err := message.Close(); err != nil {
			return result, err
		}
		parentTree, err := c.git(ctx, repo, "rev-parse", parent+"^{tree}")
		if err != nil {
			return result, err
		}
		commit := parent
		if tree != parentTree {
			commit, err = c.git(ctx, repo, "commit-tree", tree, "-p", parent, "-F", message.Name())
		}
		if err != nil {
			return result, err
		}
		// Pin the prepared commit before recording its identity or advancing HEAD.
		// Git reuses unchanged objects; no archive or second worktree is created.
		ref := fmt.Sprintf("refs/factory/intents/%s/%s/%d", commitIntentScope, input.StepID, input.Visit)
		if _, err := c.git(ctx, repo, "update-ref", ref, commit); err != nil {
			return result, err
		}
		intent = commitIntent{InputDigest: digest, Parent: parent, Commit: commit}
		if err := saveJSON(intentPath, intent); err != nil {
			return result, err
		}
	}
	if !contracts.ValidGitCommit(intent.Parent) || !contracts.ValidGitCommit(intent.Commit) {
		return result, invalid("invalid saved commit intent")
	}
	var parent string
	if intent.Commit != intent.Parent {
		parent, err = c.git(ctx, repo, "rev-parse", intent.Commit+"^")
		if err != nil {
			return result, err
		}
		if parent != intent.Parent {
			return result, invalid("prepared commit parent changed")
		}
	}
	head, err := c.git(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return result, err
	}
	if head != intent.Parent && head != intent.Commit {
		return result, invalid("workspace commit changed unexpectedly")
	}
	// Detect new edits before changing the branch; never erase or silently commit them on retry.
	if err := c.requireNoDiff(ctx, repo, "index differs from prepared commit", "--cached", "--quiet", intent.Commit, "--"); err != nil {
		return result, err
	}
	if err := c.requireNoDiff(ctx, repo, "workspace differs from prepared commit", "--quiet", intent.Commit, "--"); err != nil {
		return result, err
	}
	untracked, err := c.git(ctx, repo, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return result, err
	}
	if untracked != "" {
		return result, invalid("workspace has uncommitted files after commit preparation")
	}
	if head == intent.Parent {
		if _, err := c.git(ctx, repo, "update-ref", branch, intent.Commit, intent.Parent); err != nil {
			return result, err
		}
	}
	result = contracts.CommitResult{Outcome: contracts.OutcomeCompleted, Candidate: contracts.CandidateRef{Repository: state.Repository, BaseCommit: state.BaseCommit, Commit: intent.Commit, WorkingBranch: state.WorkingBranch}}
	return result, c.verifyCandidate(ctx, result.Candidate, lease)
}

func (c *Client) requireNoDiff(ctx context.Context, repo, reason string, args ...string) error {
	_, err := c.git(ctx, repo, append([]string{"diff"}, args...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return invalid("%s", reason)
	}
	return err
}
