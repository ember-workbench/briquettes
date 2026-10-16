// Package coder implements the coder activity executed by its own worker.
package coder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/harness"
	"example.com/software-factory/internal/workspace"
	"go.temporal.io/sdk/activity"
)

// Activity holds only the dependencies used by the coder service.
type Activity struct {
	Harness    *harness.Briquettes
	ProjectDir string
	DataDir    string
}

// Code runs one revision attempt. Temporal may execute it again after a worker
// failure, so every attempt starts from the last completed candidate in its own
// directory. A retry may repeat model calls; it never resumes a partial edit.
func (a *Activity) Code(ctx context.Context, input contracts.CodeInput) (contracts.Candidate, error) {
	roundDir := filepath.Join(a.DataDir, input.Job.ID, fmt.Sprintf("round-%d", input.Round))
	repo := filepath.Join(roundDir, fmt.Sprintf("attempt-%d", activity.GetInfo(ctx).Attempt))
	baseCommit, err := a.prepareRepository(ctx, input, repo)
	if err != nil {
		return contracts.Candidate{}, err
	}

	summary, err := a.Harness.Code(ctx, harness.Request{
		Prompt:  coderPrompt(input),
		Repo:    repo,
		LogPath: filepath.Join(roundDir, "coder.log"),
		Round:   input.Round,
	})
	if err != nil {
		return contracts.Candidate{}, err
	}

	commit, err := commitRepository(ctx, repo, input.Round)
	if err != nil {
		return contracts.Candidate{}, err
	}
	patch, err := git(ctx, repo, "diff", "--binary", baseCommit, commit)
	if err != nil {
		return contracts.Candidate{}, err
	}
	if err := os.WriteFile(filepath.Join(roundDir, "candidate.patch"), []byte(patch+"\n"), 0644); err != nil {
		return contracts.Candidate{}, fmt.Errorf("write candidate patch: %w", err)
	}

	// Returning this value records it in Temporal history. A completed activity
	// is not rerun during workflow replay. The repository itself lives on disk.
	return contracts.Candidate{
		Repo:       repo,
		Commit:     commit,
		BaseCommit: baseCommit,
		Round:      input.Round,
		Summary:    clip(summary, 12000),
		PatchURL:   fmt.Sprintf("/jobs/%s/artifacts/round-%d.patch", input.Job.ID, input.Round),
	}, nil
}

func (a *Activity) prepareRepository(ctx context.Context, input contracts.CodeInput, repo string) (string, error) {
	if err := os.RemoveAll(repo); err != nil {
		return "", err
	}
	source := a.ProjectDir
	if input.Previous != nil {
		source = input.Previous.Repo
	}
	if err := workspace.CopyTree(source, repo); err != nil {
		return "", fmt.Errorf("prepare candidate repository: %w", err)
	}
	if input.Previous != nil {
		return input.Previous.BaseCommit, nil
	}

	if _, err := git(ctx, repo, "init", "--initial-branch=main"); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "add", "."); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "commit", "-m", "Demo baseline"); err != nil {
		return "", err
	}
	return git(ctx, repo, "rev-parse", "HEAD")
}

func commitRepository(ctx context.Context, repo string, round int) (string, error) {
	if _, err := git(ctx, repo, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := git(ctx, repo, "commit", "--allow-empty", "-m", fmt.Sprintf("Factory round %d", round)); err != nil {
		return "", err
	}
	return git(ctx, repo, "rev-parse", "HEAD")
}

func clip(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}
