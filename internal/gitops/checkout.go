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
	"github.com/ember-workbench/briquettes/internal/filetree"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type preparation struct {
	InputDigest string                 `json:"input_digest"`
	Source      contracts.CandidateRef `json:"source"`
	State       repositoryState        `json:"state"`
	Initialized bool                   `json:"initialized"`
}

// Checkout pins one source for this visit and never replaces an established checkout.
func (a *Activities) Checkout(ctx context.Context, input contracts.CheckoutInput) (contracts.CheckoutResult, error) {
	var result contracts.CheckoutResult
	if input.Candidate != nil {
		if err := validateCandidate(*input.Candidate); err != nil {
			return result, err
		}
		if (input.Repository != "" && input.Repository != input.Candidate.Repository) || (input.WorkingBranch != "" && input.WorkingBranch != input.Candidate.WorkingBranch) {
			return result, invalid("candidate conflicts with repository or working branch")
		}
		if input.BaseBranch != "" && (!contracts.ValidBranch(input.BaseBranch) || input.BaseBranch == input.Candidate.WorkingBranch) {
			return result, invalid("invalid base or working branch")
		}
	} else {
		if err := validateRepository(input.Repository); err != nil {
			return result, err
		}
		if !contracts.ValidBranch(input.BaseBranch) || !contracts.ValidBranch(input.WorkingBranch) || input.BaseBranch == input.WorkingBranch {
			return result, invalid("invalid base or working branch")
		}
	}
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, contracts.PhaseCheckout)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	intentPath := filepath.Join(lease.Dir(), preparationFile)
	stage := filepath.Join(lease.Dir(), initializationDirectory)
	repo := lease.Path()
	var prep preparation
	data, err := os.ReadFile(intentPath)
	if err == nil {
		if err = json.Unmarshal(data, &prep); err != nil {
			return result, err
		}
		if prep.InputDigest != digest {
			return result, invalid("preparation inputs changed")
		}
	} else if !os.IsNotExist(err) {
		return result, err
	} else {
		entries, err := os.ReadDir(repo)
		if err != nil {
			return result, err
		}
		if len(entries) != 0 {
			return result, invalid("unprepared workspace contains files")
		}
		prep.InputDigest = digest
		if input.Candidate != nil {
			prep.Source = *input.Candidate
			prep.State = repositoryState{Repository: prep.Source.Repository, BaseBranch: input.BaseBranch, BaseCommit: prep.Source.BaseCommit, WorkingBranch: prep.Source.WorkingBranch, LastPushed: prep.Source.Commit}
			// Persist the exact supplied source before any materialization.
		} else {
			if err := os.RemoveAll(stage); err != nil {
				return result, err
			}
			if _, err := a.git(ctx, lease.Dir(), nil, "clone", "--depth=1", "--no-local", "--no-tags", "--single-branch", "--branch", input.BaseBranch, "--", input.Repository, stage); err != nil {
				return result, err
			}
			base, err := a.git(ctx, stage, nil, "rev-parse", "HEAD")
			if err != nil {
				return result, err
			}
			if _, err := a.git(ctx, stage, nil, "switch", "-c", input.WorkingBranch); err != nil {
				return result, err
			}
			prep.Source = contracts.CandidateRef{Repository: input.Repository, BaseCommit: base, Commit: base, WorkingBranch: input.WorkingBranch}
			prep.State = repositoryState{Repository: input.Repository, BaseBranch: input.BaseBranch, BaseCommit: base, WorkingBranch: input.WorkingBranch}
		}
		if err := saveJSON(intentPath, prep); err != nil {
			return result, err
		}
	}
	if _, err := os.Stat(statePath(repo)); os.IsNotExist(err) {
		if prep.Initialized {
			return result, invalid("established repository state is missing")
		}
		if !a.stageReady(ctx, stage, prep.Source) {
			if err := a.materialize(ctx, prep.Source, stage); err != nil {
				return result, err
			}
		}
		// Stage remains intact until the checkout and metadata are durably published.
		if err := filetree.Copy(stage, repo); err != nil {
			return result, err
		}
		if err := saveJSON(candidateStatePath(repo), prep.Source); err != nil {
			return result, err
		}
		if err := saveJSON(statePath(repo), prep.State); err != nil {
			return result, err
		}
	} else if err != nil {
		return result, err
	}
	if err := a.VerifyCheckout(ctx, prep.Source, lease); err != nil {
		return result, err
	}
	prep.Initialized = true
	if err := saveJSON(intentPath, prep); err != nil {
		return result, err
	}
	if err := os.RemoveAll(stage); err != nil {
		return result, err
	}
	result = contracts.CheckoutResult{Outcome: contracts.OutcomeCompleted, Workspace: input.Workspace, Candidate: prep.Source}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}

func candidateStatePath(repo string) string {
	return filepath.Join(filepath.Dir(repo), candidateStateFile)
}
func readCandidate(repo string) (contracts.CandidateRef, error) {
	var c contracts.CandidateRef
	data, err := os.ReadFile(candidateStatePath(repo))
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

// VerifyCheckout checks the pinned source while allowing partial agent edits.
func (a *Activities) VerifyCheckout(ctx context.Context, expected contracts.CandidateRef, lease *workspace.Lease) error {
	if err := validateCandidate(expected); err != nil {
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
	origin, err := a.git(ctx, repo, nil, "config", "--local", "--get", "remote.origin.url")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if err != nil || origin != expected.Repository {
		return invalid("checkout repository does not match its recorded identity")
	}
	head, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if _, err := a.git(ctx, repo, nil, "merge-base", "--is-ancestor", expected.BaseCommit, head); err != nil {
		if gitExitCode(err, 1) {
			return invalid("checkout no longer contains its baseline")
		}
		return err
	}
	branch, err := a.git(ctx, repo, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !gitExitCode(err, 1) {
		return err
	}
	if err != nil || branch != expected.WorkingBranch || head != expected.Commit {
		return invalid("checkout is not at the prepared source on its working branch")
	}
	return nil
}
func gitExitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

func (a *Activities) stageReady(ctx context.Context, stage string, source contracts.CandidateRef) bool {
	head, err := a.git(ctx, stage, nil, "rev-parse", "HEAD")
	if err != nil || head != source.Commit {
		return false
	}
	branch, err := a.git(ctx, stage, nil, "symbolic-ref", "--short", "HEAD")
	if err != nil || branch != source.WorkingBranch {
		return false
	}
	origin, err := a.git(ctx, stage, nil, "config", "--local", "--get", "remote.origin.url")
	if err != nil || origin != source.Repository {
		return false
	}
	status, err := a.git(ctx, stage, nil, "status", "--porcelain", "--untracked-files=all")
	return err == nil && status == ""
}
