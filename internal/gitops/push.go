package gitops

import (
	"context"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Push publishes the recorded candidate separately from coding. Before recording
// completion it reconciles the remote tip, accepts an already-published candidate,
// and rejects unexpected movement without force-pushing.
func (a *Activities) Push(ctx context.Context, input contracts.PushInput) (contracts.PushResult, error) {
	var result contracts.PushResult
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, contracts.PhasePush)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	repo := lease.Path()
	state, err := readState(repo)
	if err != nil {
		return result, err
	}
	if err := checkCandidate(input.Candidate, state); err != nil {
		return result, err
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	ref := contracts.GitBranchRefPrefix + state.WorkingBranch
	remote, err := a.git(ctx, repo, nil, "ls-remote", "--heads", state.Repository, ref)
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
		if _, err := a.git(ctx, repo, nil, "push", "--", state.Repository, input.Candidate.Commit+":"+ref); err != nil {
			return result, err
		}
		remote, err = a.git(ctx, repo, nil, "ls-remote", "--heads", state.Repository, ref)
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
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
