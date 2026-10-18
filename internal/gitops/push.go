package gitops

import (
	"context"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// validatePush checks local identity before an activity can trust its saved receipt.
func (c *Client) validatePush(input contracts.PushInput, lease *workspace.Lease) error {
	state, err := readState(lease.Path())
	if err != nil {
		return err
	}
	return checkCandidate(input.Candidate, state)
}

// push reconciles the exact committed candidate without force-pushing unexpected remote movement.
func (c *Client) push(ctx context.Context, input contracts.PushInput, lease *workspace.Lease) (contracts.PushResult, error) {
	var result contracts.PushResult
	repo := lease.Path()
	state, err := readState(repo)
	if err != nil {
		return result, err
	}
	if err := checkCandidate(input.Candidate, state); err != nil {
		return result, err
	}
	ref := contracts.GitBranchRefPrefix + state.WorkingBranch
	remote, err := c.git(ctx, repo, "ls-remote", "--heads", state.Repository, ref)
	if err != nil {
		return result, err
	}
	fields := strings.Fields(remote)
	tip := ""
	if len(fields) > 0 {
		tip = fields[0]
	}
	if tip != input.Candidate.Commit {
		if tip != state.LastPushed {
			return result, invalid("remote job branch changed unexpectedly")
		}
		if _, err := c.git(ctx, repo, "push", "--", state.Repository, input.Candidate.Commit+":"+ref); err != nil {
			return result, err
		}
		remote, err = c.git(ctx, repo, "ls-remote", "--heads", state.Repository, ref)
		if err != nil {
			return result, err
		}
		fields = strings.Fields(remote)
		if len(fields) == 0 || fields[0] != input.Candidate.Commit {
			return result, invalid("published branch does not match candidate")
		}
	}
	state.LastPushed = input.Candidate.Commit
	if err := saveJSON(statePath(repo), state); err != nil {
		return result, err
	}
	result = contracts.PushResult{Outcome: contracts.OutcomeCompleted, Repository: state.Repository, WorkingBranch: state.WorkingBranch, Commit: input.Candidate.Commit}
	return result, nil
}
