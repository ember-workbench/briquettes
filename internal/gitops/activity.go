// Package gitops executes mechanical Git operations. It has no agent or prompt
// dependency; each operation uses its owned workspace or an exact recorded candidate.
package gitops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"go.temporal.io/sdk/temporal"
)

// Activities executes Git under the owning persona’s lease and transport settings.
// Agents propose a commit message; these methods control commit and push effects.
type Activities struct {
	Workspaces              *workspace.Manager
	Artifacts               *artifact.Store
	GitEnv                  []string
	AuthorName, AuthorEmail string
}

type repositoryState struct {
	Repository    string `json:"repository"`
	BaseBranch    string `json:"base_branch"`
	BaseCommit    string `json:"base_commit"`
	WorkingBranch string `json:"working_branch"`
	LastPushed    string `json:"last_pushed,omitempty"`
}

func (a *Activities) acquire(ctx context.Context, inv contracts.Invocation) (*workspace.Lease, error) {
	return a.Workspaces.Acquire(ctx, contracts.WorkspaceID{JobID: inv.JobID, PersonaID: a.Workspaces.Owner()})
}
func statePath(repo string) string { return filepath.Join(repo, ".git", "factory-state.json") }
func readState(repo string) (repositoryState, error) {
	var state repositoryState
	data, err := os.ReadFile(statePath(repo))
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

func saveJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func invalid(format string, args ...any) error {
	return temporal.NewNonRetryableApplicationError(fmt.Sprintf(format, args...), "InvalidGitOperation", nil)
}

func checkCandidate(candidate contracts.CandidateRef, state repositoryState) error {
	if candidate.Repository != state.Repository || candidate.BaseCommit != state.BaseCommit || candidate.WorkingBranch != state.WorkingBranch {
		return invalid("candidate repository/baseline/branch mismatch")
	}
	return nil
}
