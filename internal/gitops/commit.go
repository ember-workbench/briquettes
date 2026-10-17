package gitops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/software-factory/internal/artifact"
	"example.com/software-factory/internal/contracts"
)

type commitIntent struct{ InputDigest, Parent, Timestamp string }

func ValidateCommitMessage(message string) error {
	if !utf8.ValidString(message) || strings.TrimSpace(message) == "" || len(message) > 8192 || strings.ContainsRune(message, 0) {
		return invalid("commit_message must be nonblank UTF-8 text, at most 8 KiB, without NUL bytes")
	}
	return nil
}

func (a *Activities) Commit(ctx context.Context, input contracts.CommitInput) (contracts.CommitResult, error) {
	var result contracts.CommitResult
	if err := ValidateCommitMessage(input.CommitMessage); err != nil {
		return result, err
	}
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
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	intentPath := filepath.Join(filepath.Dir(repo), "intents", fmt.Sprintf("%s-%d.json", input.StepID, input.Visit))
	var intent commitIntent
	if data, err := os.ReadFile(intentPath); err == nil {
		if err := json.Unmarshal(data, &intent); err != nil {
			return result, err
		}
		if intent.InputDigest != digest {
			return result, invalid("commit invocation inputs changed")
		}
	} else if !os.IsNotExist(err) {
		return result, err
	} else {
		parent, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
		if err != nil {
			return result, err
		}
		intent = commitIntent{InputDigest: digest, Parent: parent, Timestamp: time.Now().UTC().Format(time.RFC3339)}
		if err := saveJSON(intentPath, intent); err != nil {
			return result, err
		}
	}
	if err := a.Artifacts.Restore(ctx, input.JobID, input.Checkpoint, repo); err != nil {
		return result, err
	}
	// Start from the recorded parent, never from an agent-modified index.
	// Ordinary Git ignore rules decide which new source files are published.
	if _, err := a.git(ctx, repo, nil, "read-tree", intent.Parent); err != nil {
		return result, err
	}
	if _, err := a.git(ctx, repo, nil, "add", "-A", "--", "."); err != nil {
		return result, err
	}
	tree, err := a.git(ctx, repo, nil, "write-tree")
	if err != nil {
		return result, err
	}
	message, err := os.CreateTemp(filepath.Dir(repo), ".commit-message-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(message.Name())
	if _, err := message.WriteString(input.CommitMessage); err != nil {
		message.Close()
		return result, err
	}
	if err := message.Close(); err != nil {
		return result, err
	}
	commit, err := a.git(ctx, repo, []string{"GIT_AUTHOR_DATE=" + intent.Timestamp, "GIT_COMMITTER_DATE=" + intent.Timestamp}, "commit-tree", tree, "-p", intent.Parent, "-F", message.Name())
	if err != nil {
		return result, err
	}
	head, err := a.git(ctx, repo, nil, "rev-parse", "HEAD")
	if err != nil {
		return result, err
	}
	branch, err := a.git(ctx, repo, nil, "symbolic-ref", "HEAD")
	if err != nil {
		return result, err
	}
	if branch != "refs/heads/"+state.WorkingBranch {
		return result, invalid("working branch changed")
	}
	if head != commit {
		if head != intent.Parent {
			return result, invalid("workspace commit changed unexpectedly")
		}
		if _, err := a.git(ctx, repo, nil, "update-ref", branch, commit, intent.Parent); err != nil {
			return result, err
		}
	}
	bundle, err := a.bundle(ctx, input.JobID, repo)
	if err != nil {
		return result, err
	}
	result = contracts.CommitResult{Outcome: "completed", Candidate: contracts.CandidateRef{Repository: state.Repository, BaseCommit: state.BaseCommit, Commit: commit, WorkingBranch: state.WorkingBranch, GitArtifact: bundle}}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
