package gitops

import (
	"context"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// prepare pins a visit source and recovers initialization without replacing established work.
func (c *Client) prepare(ctx context.Context, input contracts.CheckoutInput, digest string, lease *workspace.Lease) (contracts.CheckoutResult, error) {
	var result contracts.CheckoutResult
	intentPath := filepath.Join(lease.Dir(), preparationFile)
	stage := filepath.Join(lease.Dir(), initializationDirectory)
	repo := lease.Path()
	prep, found, err := readPreparation(intentPath, digest)
	if err != nil {
		return result, err
	}
	if !found {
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
			if _, err := c.git(ctx, lease.Dir(), "clone", "--depth=1", "--no-local", "--no-tags", "--single-branch", "--branch", input.BaseBranch, "--", input.Repository, stage); err != nil {
				return result, err
			}
			base, err := c.git(ctx, stage, "rev-parse", "HEAD")
			if err != nil {
				return result, err
			}
			if _, err := c.git(ctx, stage, "switch", "-c", input.WorkingBranch); err != nil {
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
		if !c.stageReady(ctx, stage, prep.Source) {
			if err := c.materialize(ctx, prep.Source, stage); err != nil {
				return result, err
			}
		}
		// Stage remains intact until the checkout and metadata are durably published.
		if err := copyCheckoutTree(stage, repo); err != nil {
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
	if err := c.VerifyCheckout(ctx, prep.Source, lease); err != nil {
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
	return result, nil
}
