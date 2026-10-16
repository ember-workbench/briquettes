// Package reviewer implements the reviewer activity executed by its own worker.
package reviewer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/harness"
	"example.com/software-factory/internal/workspace"
	"go.temporal.io/sdk/activity"
)

// Activity holds only the dependencies used by the reviewer service.
type Activity struct {
	Harness    *harness.Briquettes
	ProjectDir string
	ReviewDir  string
}

// ReviewCandidate combines a deterministic acceptance check with a fresh model
// review. Model approval cannot override a failing acceptance check. The coder's
// published repository is mounted read-only and is never changed by review.
func (a *Activity) ReviewCandidate(ctx context.Context, input contracts.ReviewInput) (contracts.Review, error) {
	scratch, err := os.MkdirTemp("", "factory-review-")
	if err != nil {
		return contracts.Review{}, err
	}
	defer os.RemoveAll(scratch)

	repo := filepath.Join(scratch, "repo")
	if err := workspace.CopyTree(input.Candidate.Repo, repo); err != nil {
		return contracts.Review{}, err
	}
	if err := a.restoreAcceptanceCheck(repo); err != nil {
		return contracts.Review{}, err
	}

	logDir := filepath.Join(a.ReviewDir, input.Job.ID)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return contracts.Review{}, err
	}
	logPrefix := fmt.Sprintf("round-%d-attempt-%d", input.Candidate.Round, activity.GetInfo(ctx).Attempt)
	checksPassed, checkOutput := runAcceptanceCheck(ctx, repo)
	if ctx.Err() != nil {
		return contracts.Review{}, ctx.Err()
	}
	checkLog := filepath.Join(logDir, logPrefix+"-checks.log")
	if err := os.WriteFile(checkLog, []byte(checkOutput), 0644); err != nil {
		return contracts.Review{}, err
	}

	review, err := a.Harness.Review(ctx, harness.Request{
		Prompt:  reviewerPrompt(input, checkOutput),
		Repo:    repo,
		LogPath: filepath.Join(logDir, logPrefix+".log"),
		Round:   input.Candidate.Round,
	})
	if err != nil {
		return contracts.Review{}, err
	}
	if !checksPassed {
		review.Approved = false
		review.Feedback = clip("Acceptance checks failed:\n"+checkOutput+"\n"+review.Feedback, 12000)
	}
	return review, nil
}

func (a *Activity) restoreAcceptanceCheck(repo string) error {
	// The image contains the original test. Restore it in the scratch copy so
	// edits made by the coder cannot weaken the factory's acceptance criteria.
	original := filepath.Join(a.ProjectDir, "slugify_test.go")
	check, err := os.ReadFile(original)
	if err != nil {
		return fmt.Errorf("read original acceptance check: %w", err)
	}
	return os.WriteFile(filepath.Join(repo, "slugify_test.go"), check, 0644)
}

func runAcceptanceCheck(ctx context.Context, repo string) (bool, string) {
	command := exec.CommandContext(ctx, "go", "test", "-count=1", "./...")
	command.Dir = repo
	output, err := command.CombinedOutput()
	return err == nil, clip(string(output), 6000)
}

func clip(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}
