package gitops

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/filetree"
)

// Prepare establishes the repository baseline and job branch once. A retry reuses
// saved initialization state and preserves partial files instead of resetting them.
func (a *Activities) Prepare(ctx context.Context, input contracts.PrepareInput) (contracts.PrepareResult, error) {
	var result contracts.PrepareResult
	if err := validateRepository(input.Repository); err != nil {
		return result, err
	}
	if input.BaseBranch == input.WorkingBranch || strings.HasPrefix(input.BaseBranch, "-") || strings.HasPrefix(input.WorkingBranch, "-") {
		return result, invalid("invalid base or working branch")
	}
	for _, branch := range []string{input.BaseBranch, input.WorkingBranch} {
		if _, err := a.git(ctx, "", nil, "check-ref-format", "--branch", branch); err != nil {
			return result, invalid("invalid branch: %v", err)
		}
	}
	lease, err := a.acquire(ctx, input.Invocation)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	repo := lease.Path()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if _, err := os.Stat(statePath(repo)); os.IsNotExist(err) {
		stage := filepath.Join(filepath.Dir(repo), ".initializing")
		intentPath := filepath.Join(filepath.Dir(repo), "initialization.json")
		var state repositoryState
		if data, err := os.ReadFile(intentPath); err == nil {
			if err := json.Unmarshal(data, &state); err != nil {
				return result, err
			}
			if state.Repository != input.Repository || state.BaseBranch != input.BaseBranch || state.WorkingBranch != input.WorkingBranch {
				return result, invalid("initialization inputs changed")
			}
		} else if !os.IsNotExist(err) {
			return result, err
		} else {
			entries, err := os.ReadDir(repo)
			if err != nil {
				return result, err
			}
			if len(entries) != 0 {
				return result, invalid("unprepared workspace contains files; refusing to replace partial work")
			}
			if err := os.RemoveAll(stage); err != nil {
				return result, err
			}
			if _, err := a.git(ctx, filepath.Dir(repo), nil, "clone", "--single-branch", "--branch", input.BaseBranch, "--", input.Repository, stage); err != nil {
				return result, err
			}
			base, err := a.git(ctx, stage, nil, "rev-parse", "HEAD")
			if err != nil {
				return result, err
			}
			if _, err := a.git(ctx, stage, nil, "switch", "-c", input.WorkingBranch); err != nil {
				return result, err
			}
			state = repositoryState{Repository: input.Repository, BaseBranch: input.BaseBranch, BaseCommit: base, WorkingBranch: input.WorkingBranch}
			if err := saveJSON(intentPath, state); err != nil {
				return result, err
			}
		}
		// Keep the complete staging checkout until publication finishes. A crash
		// during copying can resume without recloning or erasing source files.
		if err := filetree.Copy(stage, repo); err != nil {
			return result, err
		}
		if err := saveJSON(statePath(repo), state); err != nil {
			return result, err
		}
		if err := os.RemoveAll(stage); err != nil {
			return result, err
		}
	}
	state, err := readState(repo)
	if err != nil {
		return result, err
	}
	if state.Repository != input.Repository || state.BaseBranch != input.BaseBranch || state.WorkingBranch != input.WorkingBranch {
		return result, invalid("workspace preparation inputs changed")
	}
	if _, err := a.git(ctx, repo, nil, "cat-file", "-e", state.BaseCommit+"^{commit}"); err != nil {
		return result, invalid("recorded baseline is unavailable")
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	result = contracts.PrepareResult{Outcome: "completed", Workspace: contracts.WorkspaceID{JobID: input.JobID, PersonaID: a.Workspaces.Owner()}, BaseCommit: state.BaseCommit}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}

func validateRepository(repository string) error {
	u, err := url.Parse(repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(strings.Split(strings.Trim(u.Path, "/"), "/")) != 2 {
		return invalid("expected canonical GitHub repository")
	}
	return nil
}
