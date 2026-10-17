package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// commitIntent records a prepared commit before advancing the working branch.
// A retry can recover that exact object from either the parent or committed HEAD.
type commitIntent struct{ InputDigest, Parent, Commit string }

func ValidateCommitMessage(message string) error {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || len(message) > 8192 || strings.ContainsRune(message, 0) {
		return invalid("commit_message must be nonblank UTF-8 text, at most 8 KiB, without NUL bytes")
	}
	return nil
}

// Commit is the independently configurable activity for committing an owned workspace.
func (a *Activities) Commit(ctx context.Context, input contracts.CommitInput) (contracts.CommitResult, error) {
	lease, err := a.acquire(ctx, input.Invocation)
	if err != nil {
		return contracts.CommitResult{}, err
	}
	defer lease.Close()
	return a.commitLocked(ctx, input, lease, "standalone")
}

// CommitWorkspace is used by implementation while it already holds the workspace lease.
// Its recovery identity is separate from independently configured git.commit steps.
func (a *Activities) CommitWorkspace(ctx context.Context, input contracts.CommitInput, lease *workspace.Lease) (contracts.CommitResult, error) {
	return a.commitLocked(ctx, input, lease, "implementation")
}

func (a *Activities) commitLocked(ctx context.Context, input contracts.CommitInput, lease *workspace.Lease, scope string) (contracts.CommitResult, error) {
	var result contracts.CommitResult
	if err := ValidateCommitMessage(input.CommitMessage); err != nil {
		return result, err
	}
	repo := lease.Path()
	state, err := readState(repo)
	if err != nil {
		return result, err
	}
	branch, err := a.git(ctx, repo, nil, "symbolic-ref", "HEAD")
	if err != nil {
		return result, err
	}
	if branch != "refs/heads/"+state.WorkingBranch {
		return result, invalid("working branch changed")
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	intentPath := filepath.Join(filepath.Dir(repo), "intents", scope, fmt.Sprintf("%s-%d.json", input.StepID, input.Visit))
	var intent commitIntent
	if data, err := os.ReadFile(intentPath); err == nil {
		if err := json.Unmarshal(data, &intent); err != nil {
			return result, err
		}
		if intent.InputDigest != digest {
			return result, invalid("commit invocation inputs changed")
		}
	} else if !os.IsNotExist(err) {
		return result, err
	} else {
		parent, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
		if err != nil {
			return result, err
		}
		// Rebuild the index from the parent, respecting normal Git ignore behavior.
		if _, err := a.git(ctx, repo, nil, "read-tree", parent); err != nil {
			return result, err
		}
		if _, err := a.git(ctx, repo, nil, "add", "-A", "--", "."); err != nil {
			return result, err
		}
		tree, err := a.git(ctx, repo, nil, "write-tree")
		if err != nil {
			return result, err
		}
		message, err := os.CreateTemp(filepath.Dir(repo), ".commit-message-*")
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
		commit, err := a.git(ctx, repo, nil, "commit-tree", tree, "-p", parent, "-F", message.Name())
		if err != nil {
			return result, err
		}
		// Pin the prepared commit before recording its identity or advancing HEAD.
		// Git reuses unchanged objects; no archive or second worktree is created.
		ref := fmt.Sprintf("refs/factory/intents/%s/%s/%d", scope, input.StepID, input.Visit)
		if _, err := a.git(ctx, repo, nil, "update-ref", ref, commit); err != nil {
			return result, err
		}
		intent = commitIntent{InputDigest: digest, Parent: parent, Commit: commit}
		if err := saveJSON(intentPath, intent); err != nil {
			return result, err
		}
	}
	if !commitPattern.MatchString(intent.Parent) || !commitPattern.MatchString(intent.Commit) {
		return result, invalid("invalid saved commit intent")
	}
	parent, err := a.git(ctx, repo, nil, "rev-parse", intent.Commit+"^")
	if err != nil {
		return result, err
	}
	if parent != intent.Parent {
		return result, invalid("prepared commit parent changed")
	}
	head, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
	if err != nil {
		return result, err
	}
	if head != intent.Parent && head != intent.Commit {
		return result, invalid("workspace commit changed unexpectedly")
	}
	// Detect new edits before changing the branch; never erase or silently commit them on retry.
	if err := a.requireNoDiff(ctx, repo, "index differs from prepared commit", "--cached", "--quiet", intent.Commit, "--"); err != nil {
		return result, err
	}
	if err := a.requireNoDiff(ctx, repo, "workspace differs from prepared commit", "--quiet", intent.Commit, "--"); err != nil {
		return result, err
	}
	untracked, err := a.git(ctx, repo, nil, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return result, err
	}
	if untracked != "" {
		return result, invalid("workspace has uncommitted files after commit preparation")
	}
	if head == intent.Parent {
		if _, err := a.git(ctx, repo, nil, "update-ref", branch, intent.Commit, intent.Parent); err != nil {
			return result, err
		}
	}
	result = contracts.CommitResult{Outcome: "completed", Candidate: contracts.CandidateRef{Repository: state.Repository, BaseCommit: state.BaseCommit, Commit: intent.Commit, WorkingBranch: state.WorkingBranch}}
	return result, a.VerifyCandidate(ctx, result.Candidate, lease)
}

// VerifyCandidate prevents a successful coding result with dirty files or a different HEAD.
func (a *Activities) VerifyCandidate(ctx context.Context, candidate contracts.CandidateRef, lease *workspace.Lease) error {
	state, err := readState(lease.Path())
	if err != nil {
		return err
	}
	if err := checkCandidate(candidate, state); err != nil {
		return err
	}
	head, err := a.git(ctx, lease.Path(), nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	branch, err := a.git(ctx, lease.Path(), nil, "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if head != candidate.Commit || branch != "refs/heads/"+candidate.WorkingBranch {
		return invalid("workspace no longer matches committed candidate")
	}
	status, err := a.git(ctx, lease.Path(), nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if status != "" {
		return invalid("coding workspace has uncommitted changes")
	}
	return nil
}

func (a *Activities) requireNoDiff(ctx context.Context, repo, reason string, args ...string) error {
	_, err := a.git(ctx, repo, nil, append([]string{"diff"}, args...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return invalid("%s", reason)
	}
	return err
}
