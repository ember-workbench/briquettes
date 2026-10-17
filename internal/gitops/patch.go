package gitops

import (
	"context"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

func (a *Activities) ExportPatch(ctx context.Context, input contracts.ExportInput) (contracts.ExportResult, error) {
	var result contracts.ExportResult
	lease, err := a.acquire(ctx, input.Invocation)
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
	patch, err := a.git(ctx, repo, nil, "diff", "--binary", input.Candidate.BaseCommit, input.Candidate.Commit)
	if err != nil {
		return result, err
	}
	ref, err := a.Artifacts.Put(ctx, input.JobID, "text/x-patch", strings.NewReader(patch+"\n"))
	if err != nil {
		return result, err
	}
	result = contracts.ExportResult{Outcome: "completed", Patch: ref}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
