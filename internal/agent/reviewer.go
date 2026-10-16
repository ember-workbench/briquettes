package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"example.com/software-factory/internal/factory"
	"example.com/software-factory/internal/harness"
	"example.com/software-factory/internal/process"
	"go.temporal.io/sdk/activity"
)

// ReviewCandidate combines a deterministic acceptance check with a fresh model
// review. Model approval cannot override a failing acceptance check. The coder's
// published repository is mounted read-only and is never changed by review.
func (activities *Activities) ReviewCandidate(ctx context.Context, input factory.ReviewInput) (factory.Review, error) {
	stopHeartbeat := heartbeat(ctx)
	defer stopHeartbeat()

	scratch, err := os.MkdirTemp("", "factory-review-")
	if err != nil {
		return factory.Review{}, err
	}
	defer os.RemoveAll(scratch)

	repo := filepath.Join(scratch, "repo")
	if err := copyTree(input.Candidate.Repo, repo); err != nil {
		return factory.Review{}, err
	}
	if err := activities.restoreAcceptanceCheck(repo); err != nil {
		return factory.Review{}, err
	}

	logDir := filepath.Join(activities.ReviewDir, input.Job.ID)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return factory.Review{}, err
	}
	logPrefix := fmt.Sprintf("round-%d-attempt-%d", input.Candidate.Round, activity.GetInfo(ctx).Attempt)
	checksPassed, checkOutput := runAcceptanceCheck(ctx, repo)
	if ctx.Err() != nil {
		return factory.Review{}, ctx.Err()
	}
	checkLog := filepath.Join(logDir, logPrefix+"-checks.log")
	if err := os.WriteFile(checkLog, []byte(checkOutput), 0644); err != nil {
		return factory.Review{}, err
	}

	review, err := activities.Harness.Review(ctx, harness.Request{
		Prompt:  reviewerPrompt(input, checkOutput),
		Repo:    repo,
		LogPath: filepath.Join(logDir, logPrefix+".log"),
		Round:   input.Candidate.Round,
	})
	if err != nil {
		return factory.Review{}, err
	}
	if !checksPassed {
		review.Approved = false
		review.Feedback = clip("Acceptance checks failed:\n"+checkOutput+"\n"+review.Feedback, 12000)
	}
	return review, nil
}

func (activities *Activities) restoreAcceptanceCheck(repo string) error {
	// The image contains the original test. Restore it in the scratch copy so
	// edits made by the coder cannot weaken the factory's acceptance criteria.
	original := filepath.Join(activities.ProjectDir, "slugify_test.go")
	check, err := os.ReadFile(original)
	if err != nil {
		return fmt.Errorf("read original acceptance check: %w", err)
	}
	return os.WriteFile(filepath.Join(repo, "slugify_test.go"), check, 0644)
}

func runAcceptanceCheck(ctx context.Context, repo string) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	var output bytes.Buffer
	err := process.Run(ctx, process.Command{
		Name:   "go",
		Args:   []string{"test", "-count=1", "./..."},
		Dir:    repo,
		Output: &output,
	})
	return err == nil, clip(output.String(), 6000)
}
