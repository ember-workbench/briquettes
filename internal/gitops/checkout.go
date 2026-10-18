package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Checkout initializes a working branch or checks out an exact published
// candidate. It owns repository setup independently of agent invocation.
func (a *Activities) Checkout(ctx context.Context, input contracts.CheckoutInput) (contracts.CheckoutResult, error) {
	if input.Candidate == nil {
		return a.checkoutBranch(ctx, input)
	}
	var result contracts.CheckoutResult
	if input.Repository != "" || input.BaseBranch != "" || input.WorkingBranch != "" {
		return result, invalid("checkout requires either branch inputs or a candidate")
	}
	if err := validateCandidate(*input.Candidate); err != nil {
		return result, err
	}
	lease, err := a.acquire(ctx, input.Invocation)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		return result, a.VerifyCheckout(ctx, input.Candidate, lease)
	}
	checkout := filepath.Join(lease.Path(), "candidate")
	saved, err := readCandidate(checkout)
	if err != nil && !os.IsNotExist(err) {
		return result, err
	}
	if os.IsNotExist(err) || saved != *input.Candidate {
		if err := a.materialize(ctx, *input.Candidate, checkout); err != nil {
			return result, err
		}
		if err := saveJSON(candidateStatePath(checkout), input.Candidate); err != nil {
			return result, err
		}
	}
	if err := a.VerifyCheckout(ctx, input.Candidate, lease); err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(lease.Path(), "notes"), 0700); err != nil {
		return result, err
	}
	result = contracts.CheckoutResult{Outcome: "completed", Workspace: contracts.WorkspaceID{JobID: input.JobID, PersonaID: a.Workspaces.Owner()}, BaseCommit: input.Candidate.BaseCommit}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}

func candidateStatePath(repo string) string {
	return filepath.Join(repo, ".git", "factory-candidate.json")
}

func readCandidate(repo string) (contracts.CandidateRef, error) {
	var candidate contracts.CandidateRef
	data, err := os.ReadFile(candidateStatePath(repo))
	if err != nil {
		return candidate, err
	}
	err = json.Unmarshal(data, &candidate)
	return candidate, err
}

// VerifyCheckout only inspects local files under the caller's lease. It never
// fetches, resets files, or repairs a missing checkout during an agent retry.
func (a *Activities) VerifyCheckout(ctx context.Context, candidate *contracts.CandidateRef, lease *workspace.Lease) error {
	repo := lease.Path()
	var repository, base, branch string
	if candidate == nil {
		state, err := readState(repo)
		if err != nil {
			if os.IsNotExist(err) {
				return invalid("coding requires a completed git.checkout: %v", err)
			}
			return err
		}
		repository, base, branch = state.Repository, state.BaseCommit, state.WorkingBranch
	} else {
		if err := validateCandidate(*candidate); err != nil {
			return err
		}
		repo = filepath.Join(repo, "candidate")
		saved, err := readCandidate(repo)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if os.IsNotExist(err) || saved != *candidate {
			return invalid("review requires git.checkout for the supplied candidate")
		}
		repository, base = candidate.Repository, candidate.BaseCommit
	}
	// Read the configured URL, without Git transport rewrites.
	origin, err := a.git(ctx, repo, nil, "config", "--local", "--get", "remote.origin.url")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if err != nil || origin != repository {
		return invalid("checkout repository does not match its recorded identity")
	}
	head, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if _, err := a.git(ctx, repo, nil, "merge-base", "--is-ancestor", base, head); err != nil {
		if gitExitCode(err, 1) {
			return invalid("checkout no longer contains its baseline")
		}
		return err
	}
	actualBranch, err := a.git(ctx, repo, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if candidate == nil {
		if err != nil || actualBranch != branch {
			return invalid("coding checkout is not on its working branch")
		}
		return nil // Partial coding changes must survive retries.
	}
	if head != candidate.Commit || err == nil {
		return invalid("review checkout is not detached at the supplied candidate")
	}
	status, err := a.git(ctx, repo, nil, "status", "--porcelain", "--untracked-files=all", "--ignored")
	if err != nil {
		return err
	}
	if status != "" {
		return invalid("review checkout has modified or extra files")
	}
	return nil
}

func gitExitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}
