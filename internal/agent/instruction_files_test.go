package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
)

func TestImplementationLoadsArbitraryInstructionFilesInOrderOnRetry(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	require.NoError(t, err)
	root := filepath.Join(lease.Path(), ".midnight/workflows/software-change")
	lease.Close()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "team"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "guide.txt"), []byte("shared project guidance"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "team", "build-notes"), []byte("specific build guidance"), 0600))
	input.InstructionFiles = []string{".midnight/workflows/software-change/guide.txt", ".midnight/workflows/software-change/team/build-notes"}
	fake.fail = true
	_, err = a.Implement(context.Background(), input)
	require.ErrorContains(t, err, "interrupted")
	// A new attempt reads the retained working files, with a fresh session.
	require.NoError(t, os.WriteFile(filepath.Join(root, "guide.txt"), []byte("updated project guidance"), 0600))
	_, err = a.Implement(context.Background(), input)
	require.NoError(t, err)
	require.Len(t, fake.requests, 2)
	first, retry := fake.requests[0].Prompt, fake.requests[1].Prompt
	require.Contains(t, first, "guide.txt")
	require.Contains(t, first, ".midnight/workflows/software-change/guide.txt")
	require.Contains(t, first, "team/build-notes")
	require.Contains(t, first, "shared project guidance")
	require.Less(t, strings.Index(first, "shared project guidance"), strings.Index(first, "specific build guidance"))
	require.Contains(t, retry, "updated project guidance")
	require.NotContains(t, retry, "shared project guidance")
	require.Contains(t, retry, input.Instructions)
	require.Contains(t, retry, input.TaskTitle)
	require.Contains(t, retry, "Execution protocol:")
}

func TestReviewLoadsInstructionsFromCandidateCheckout(t *testing.T) {
	a, fake, review, checkout, remote := reviewFixture(t)
	// Publish a candidate whose instruction file differs from the workspace root.
	seed := filepath.Join(t.TempDir(), "seed")
	gitCommand(t, filepath.Dir(seed), "clone", "--branch", review.Candidate.WorkingBranch, remote, seed)
	require.NoError(t, os.MkdirAll(filepath.Join(seed, ".midnight/workflows/software-change"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(seed, ".midnight/workflows/software-change", "review-guide.txt"), []byte("review this exact candidate"), 0600))
	gitCommand(t, seed, "add", ".midnight/workflows/software-change/review-guide.txt")
	gitCommand(t, seed, "commit", "-m", "project review instructions")
	next := *review.Candidate
	next.Commit = gitCommand(t, seed, "rev-parse", "HEAD")
	gitCommand(t, seed, "push", "origin", next.WorkingBranch)
	inv := review.Invocation
	inv.Visit++
	nextWorkspace := workspace.For(inv, "reviewer")
	_, err := checkout.Checkout(context.Background(), gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: nextWorkspace, Candidate: &next})
	require.NoError(t, err)
	lease, err := a.Workspaces.Acquire(context.Background(), review.Workspace)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(lease.Path(), ".midnight/workflows/software-change"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(lease.Path(), ".midnight/workflows/software-change", "review-guide.txt"), []byte("wrong workspace instructions"), 0600))
	lease.Close()
	review.Visit++
	review.Workspace = nextWorkspace
	review.Candidate = &next
	review.InstructionFiles = []string{".midnight/workflows/software-change/review-guide.txt"}
	fake.response = `{"commit_title":"fix: review","summary":"reviewed","approved":true}`
	_, err = a.Review(context.Background(), review)
	require.NoError(t, err)
	require.Len(t, fake.requests, 1)
	require.Contains(t, fake.requests[0].Prompt, "review this exact candidate")
	require.NotContains(t, fake.requests[0].Prompt, "wrong workspace instructions")
}

func TestInstructionFileFailurePreventsAgentInvocation(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(lease.Path(), ".midnight/workflows/software-change"), 0700))
	lease.Close()
	input.InstructionFiles = []string{".midnight/workflows/software-change/missing.md"}
	_, err = a.Implement(context.Background(), input)
	require.ErrorContains(t, err, "missing.md")
	require.Empty(t, fake.requests)
}

func TestInstructionFilesStayWithinWorkflowDirectory(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, ".midnight/workflows/software-change")
	require.NoError(t, os.MkdirAll(root, 0700))
	out := filepath.Join(t.TempDir(), "outside.md")
	require.NoError(t, os.WriteFile(out, []byte("outside content"), 0600))
	require.NoError(t, os.Symlink(out, filepath.Join(root, "escape.md")))
	for _, path := range []string{"../outside.md", out, "escape.md", ".", "missing.md"} {
		_, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/" + path})
		require.Error(t, err, "path: %s", path)
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "inside.txt"), []byte("inside content"), 0600))
	require.NoError(t, os.Symlink("inside.txt", filepath.Join(root, "alias.txt")))
	files, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/alias.txt"})
	require.NoError(t, err)
	require.Equal(t, []InstructionFile{{Path: ".midnight/workflows/software-change/alias.txt", Content: "inside content"}}, files)
}

func TestInstructionFilesRequireBoundedText(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, ".midnight/workflows/software-change")
	require.NoError(t, os.MkdirAll(root, 0700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "directory"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "binary"), []byte{0xff}, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "large"), []byte(strings.Repeat("a", 64*1024+1)), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "half"), []byte(strings.Repeat("b", 32*1024+1)), 0600))
	for _, paths := range [][]string{{"directory"}, {"binary"}, {"large"}, {"half", "half"}} {
		resolved := make([]string, len(paths))
		for i, path := range paths {
			resolved[i] = ".midnight/workflows/software-change/" + path
		}
		_, err := loadInstructionFiles(repo, resolved)
		require.Error(t, err, "paths: %v", paths)
	}
	files, err := loadInstructionFiles("/missing-checkout", nil)
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestInstructionFilesResolveOnlyUnderWorkflowRoot(t *testing.T) {
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".midnight/workflows/software-change"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "IMPLEMENT.md"), []byte("wrong root"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".midnight/workflows/software-change", "IMPLEMENT.md"), []byte("workflow root"), 0600))
	files, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/IMPLEMENT.md"})
	require.NoError(t, err)
	require.Equal(t, []InstructionFile{{Path: ".midnight/workflows/software-change/IMPLEMENT.md", Content: "workflow root"}}, files)
	// Staying inside the repository is insufficient: files must stay in .midnight/workflows/software-change.
	require.NoError(t, os.Symlink("../../../IMPLEMENT.md", filepath.Join(repo, ".midnight/workflows/software-change", "escape.md")))
	_, err = loadInstructionFiles(repo, []string{".midnight/workflows/software-change/escape.md"})
	require.Error(t, err)
}

func TestWorkflowRootCannotEscapeRepository(t *testing.T) {
	repo, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(repo, "IMPLEMENT.md"), []byte("wrong root"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "IMPLEMENT.md"), []byte("outside"), 0600))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".midnight/workflows"), 0700))
	require.NoError(t, os.Symlink(outside, filepath.Join(repo, ".midnight/workflows/software-change")))
	_, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/IMPLEMENT.md"})
	require.Error(t, err)
}

func TestWorkflowDirectoryCannotPointToSibling(t *testing.T) {
	repo := t.TempDir()
	sibling := filepath.Join(repo, ".midnight/workflows/investigate")
	require.NoError(t, os.MkdirAll(sibling, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(sibling, "GUIDE.md"), []byte("another workflow's instructions"), 0600))
	require.NoError(t, os.Symlink("investigate", filepath.Join(repo, ".midnight/workflows/software-change")))
	_, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/GUIDE.md"})
	require.Error(t, err)
}

func TestOldWorkflowDirectoryDoesNotSupplyInstructions(t *testing.T) {
	repo := t.TempDir()
	for _, directory := range []string{".workflow", ".midnight/instructions"} {
		require.NoError(t, os.MkdirAll(filepath.Join(repo, directory), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, directory, "IMPLEMENT.md"), []byte("old"), 0600))
	}
	_, err := loadInstructionFiles(repo, []string{".midnight/workflows/software-change/IMPLEMENT.md"})
	require.Error(t, err)
}

func TestInstructionFilesAreScopedToSelectedWorkflow(t *testing.T) {
	repo := t.TempDir()
	for _, name := range []string{"software-change", "investigate"} {
		root := filepath.Join(repo, ".midnight/workflows", name)
		require.NoError(t, os.MkdirAll(root, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(root, "GUIDE.md"), []byte(name), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("human documentation"), 0600))
	}
	files, err := loadInstructionFiles(repo, []string{".midnight/workflows/investigate/GUIDE.md"})
	require.NoError(t, err)
	require.Equal(t, []InstructionFile{{Path: ".midnight/workflows/investigate/GUIDE.md", Content: "investigate"}}, files)
	root := filepath.Join(repo, ".midnight/workflows/software-change")
	require.NoError(t, os.Symlink("../investigate/GUIDE.md", filepath.Join(root, "sibling.md")))
	_, err = loadInstructionFiles(repo, []string{".midnight/workflows/software-change/sibling.md"})
	require.Error(t, err)
}

func TestInstructionFilesRejectPathsOutsideWorkflowDirectory(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, ".midnight/workflows/software-change")
	require.NoError(t, os.MkdirAll(root, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "IMPLEMENT.md"), []byte("guidance"), 0600))
	for _, paths := range [][]string{
		{"IMPLEMENT.md"},
		{".midnight/instructions/IMPLEMENT.md"},
		{".midnight/workflows/IMPLEMENT.md"},
		{".midnight/workflows/software-change/../software-change/IMPLEMENT.md"},
		{".midnight/workflows/software-change/IMPLEMENT.md", ".midnight/workflows/other/IMPLEMENT.md"},
	} {
		_, err := loadInstructionFiles(repo, paths)
		require.Error(t, err, "paths: %v", paths)
	}
}
