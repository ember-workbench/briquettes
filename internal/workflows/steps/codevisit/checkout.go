package codevisit

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/workspace"
)

const preparationsDirectory = "preparations"
const previousCheckoutDirectory = "previous"
const preparationConfigKey = "factory.preparation"

func preparationPaths(input CheckoutInput, lease *workspace.Lease) (record, stage, previous string) {
	dir := filepath.Join(lease.Dir(), preparationsDirectory, input.StepID, strconv.Itoa(input.Visit))
	return filepath.Join(dir, preparationFile), filepath.Join(dir, initializationDirectory), filepath.Join(dir, previousCheckoutDirectory)
}

// prepare reconciles one explicit preparation invocation. A new invocation may
// refresh its selected directory; a retry never resets subsequent work.
func (c *Client) prepare(ctx context.Context, input CheckoutInput, digest string, lease *workspace.Lease, source *workspace.Lease) (CheckoutResult, error) {
	result := CheckoutResult{Outcome: OutcomeCompleted, Workspace: input.Workspace}
	record, stage, previous := preparationPaths(input, lease)
	prep, found, err := readPreparation(record, digest)
	if err != nil {
		return result, err
	}
	if found && prep.Initialized {
		if _, err := c.CurrentCandidate(ctx, lease); err != nil {
			return result, err
		}
		result.Candidate = prep.Source
		return result, nil
	}
	if !found {
		if _, err := readState(lease.Path()); os.IsNotExist(err) {
			entries, err := os.ReadDir(lease.Path())
			if err != nil {
				return result, err
			}
			if len(entries) != 0 {
				return result, invalid("unprepared workspace contains files")
			}
		} else if err != nil {
			return result, err
		}
		prep.InputDigest = digest
		if input.Candidate != nil {
			prep.Source = *input.Candidate
			prep.State = repositoryState{Repository: prep.Source.Repository, BaseBranch: input.BaseBranch, BaseCommit: prep.Source.BaseCommit, WorkingBranch: prep.Source.WorkingBranch, LastPushed: prep.Source.Commit}
			if source != nil {
				state, err := readState(source.Path())
				if err != nil {
					return result, err
				}
				if err := checkCandidate(prep.Source, state); err != nil {
					return result, err
				}
				prep.State.LastPushed = state.LastPushed
			}
		} else {
			if err := os.RemoveAll(stage); err != nil {
				return result, err
			}
			if err := os.MkdirAll(filepath.Dir(stage), 0700); err != nil {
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
			prep.Source = CandidateRef{Repository: input.Repository, BaseCommit: base, Commit: base, WorkingBranch: input.WorkingBranch}
			prep.State = repositoryState{Repository: input.Repository, BaseBranch: input.BaseBranch, BaseCommit: base, WorkingBranch: input.WorkingBranch}
		}
		if err := saveJSON(record, prep); err != nil {
			return result, err
		}
	}
	if _, err := os.Stat(stage); os.IsNotExist(err) && c.preparationPublished(ctx, lease.Path(), digest, prep.Source) {
		// A previous attempt already renamed the verified stage into place.
	} else {
		if err != nil && !os.IsNotExist(err) {
			return result, err
		}
		if !c.stageReady(ctx, stage, prep.Source) {
			if source != nil {
				if err := c.materializeLocal(ctx, prep.Source, source.Path(), stage); err != nil {
					return result, err
				}
			} else if err := c.materialize(ctx, prep.Source, stage); err != nil {
				return result, err
			}
		}
		if err := validateCheckoutTree(stage); err != nil {
			return result, err
		}
		if _, err := c.git(ctx, stage, "config", "--local", preparationConfigKey, digest); err != nil {
			return result, err
		}
		if err := os.Rename(lease.Path(), previous); err != nil {
			return result, err
		}
		if err := os.Rename(stage, lease.Path()); err != nil {
			if restoreErr := os.Rename(previous, lease.Path()); restoreErr != nil {
				return result, invalid("publish checkout: %v; restore prior checkout: %v", err, restoreErr)
			}
			return result, err
		}
	}
	if err := saveJSON(statePath(lease.Path()), prep.State); err != nil {
		return result, err
	}
	if err := saveJSON(candidateStatePath(lease.Path()), prep.Source); err != nil {
		return result, err
	}
	prep.Initialized = true
	if err := saveJSON(record, prep); err != nil {
		return result, err
	}
	if err := os.RemoveAll(previous); err != nil {
		return result, err
	}
	result.Candidate = prep.Source
	return result, nil
}

func (c *Client) preparationPublished(ctx context.Context, repo, digest string, source CandidateRef) bool {
	published, err := c.git(ctx, repo, "config", "--local", "--get", preparationConfigKey)
	return err == nil && published == digest && c.stageReady(ctx, repo, source)
}

// materializeLocal transfers committed Git objects, never working-tree edits.
func (c *Client) materializeLocal(ctx context.Context, candidate CandidateRef, source, destination string) error {
	if err := ValidateCandidate(candidate); err != nil {
		return err
	}
	if _, err := c.git(ctx, source, "merge-base", "--is-ancestor", candidate.BaseCommit, candidate.Commit); err != nil {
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
	if _, err := c.git(ctx, destination, "fetch", "--no-tags", "--", source, candidate.Commit); err != nil {
		return err
	}
	_, err := c.git(ctx, destination, "checkout", "-B", candidate.WorkingBranch, candidate.Commit)
	return err
}
