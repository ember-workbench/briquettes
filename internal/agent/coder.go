package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"example.com/software-factory/internal/factory"
	"example.com/software-factory/internal/harness"
	"go.temporal.io/sdk/activity"
)

// Code runs one revision attempt. Temporal may execute it again after a worker
// failure, so every attempt starts from the last completed candidate in its own
// directory. A retry may repeat model calls; it never resumes a partial edit.
func (activities *Activities) Code(ctx context.Context, input factory.CodeInput) (factory.Candidate, error) {
	stopHeartbeat := heartbeat(ctx)
	defer stopHeartbeat()

	roundDir := filepath.Join(activities.DataDir, input.Job.ID, fmt.Sprintf("round-%d", input.Round))
	repo := filepath.Join(roundDir, fmt.Sprintf("attempt-%d", activity.GetInfo(ctx).Attempt))
	baseCommit, err := activities.prepareRepository(ctx, input, repo)
	if err != nil {
		return factory.Candidate{}, err
	}

	summary, err := activities.Harness.Code(ctx, harness.Request{
		Prompt:  coderPrompt(input),
		Repo:    repo,
		LogPath: filepath.Join(roundDir, "coder.log"),
		Round:   input.Round,
	})
	if err != nil {
		return factory.Candidate{}, err
	}

	commit, err := commitRepository(ctx, repo, input.Round)
	if err != nil {
		return factory.Candidate{}, err
	}
	patch, err := git(ctx, repo, "diff", "--binary", baseCommit, commit)
	if err != nil {
		return factory.Candidate{}, err
	}
	if err := os.WriteFile(filepath.Join(roundDir, "candidate.patch"), []byte(patch+"\n"), 0644); err != nil {
		return factory.Candidate{}, fmt.Errorf("write candidate patch: %w", err)
	}

	// Returning this value records it in Temporal history. A completed activity
	// is not rerun during workflow replay. The repository itself lives on disk.
	return factory.Candidate{
		Repo:       repo,
		Commit:     commit,
		BaseCommit: baseCommit,
		Round:      input.Round,
		Summary:    clip(summary, 12000),
		PatchURL:   fmt.Sprintf("/jobs/%s/artifacts/round-%d.patch", input.Job.ID, input.Round),
	}, nil
}

func (activities *Activities) prepareRepository(ctx context.Context, input factory.CodeInput, repo string) (string, error) {
	if err := os.RemoveAll(repo); err != nil {
		return "", err
	}
	source := activities.ProjectDir
	if input.Previous != nil {
		source = input.Previous.Repo
	}
	if err := copyTree(source, repo); err != nil {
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
