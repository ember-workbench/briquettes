package repositoryworkflow

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func gitFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	require.NoError(t, os.Mkdir(repo, 0700))
	gitTest(t, repo, "init", "-b", "main")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/example/project.git")
	data, err := os.ReadFile("../../tests/fixtures/workflows/report-fixture/workflow.yaml")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".midnight/workflows/report-fixture"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".midnight/workflows/report-fixture/workflow.yaml"), data, 0600))
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "main")
	return repo, string(data)
}
func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	flags := []string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}
	cmd := exec.Command("git", append(flags, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}
func TestLoadRequestedBranchAndName(t *testing.T) {
	repo, data := gitFixture(t)
	main := gitTest(t, repo, "rev-parse", "HEAD")
	gitTest(t, repo, "checkout", "-b", "feature/custom-flow")
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".midnight/workflows/report-fixture/workflow.yaml"), []byte(strings.ReplaceAll(data, "Investigate the task", "Investigate the branch task")), 0600))
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "branch")
	branch := gitTest(t, repo, "rev-parse", "HEAD")
	temp := t.TempDir()
	loader := &Loader{TempDir: temp}
	for ref, sha := range map[string]string{"main": main, "feature/custom-flow": branch} {
		got, err := loader.Load(context.Background(), "https://github.com/example/project.git", ref, "report-fixture")
		require.NoError(t, err)
		require.Equal(t, sha, got.Source.Commit)
		require.Equal(t, ".midnight/workflows/report-fixture/workflow.yaml", got.Source.Path)
		require.Equal(t, "report-fixture", got.Definition.Name)
		entries, err := os.ReadDir(temp)
		require.NoError(t, err)
		require.Empty(t, entries)
	}
}
func TestLoadInvalidSourcesAndCleanup(t *testing.T) {
	repo, data := gitFixture(t)
	for name, content := range map[string]string{"name": strings.Replace(data, "name: report-fixture", "name: other", 1), "yaml": "invalid: [", "size": strings.Repeat("x", 256*1024+1)} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(repo, ".midnight/workflows/report-fixture/workflow.yaml"), []byte(content), 0600))
			gitTest(t, repo, "add", ".")
			gitTest(t, repo, "commit", "-m", name)
			temp := t.TempDir()
			_, err := (&Loader{TempDir: temp}).Load(context.Background(), "https://github.com/example/project.git", "main", "report-fixture")
			require.ErrorIs(t, err, ErrInvalidSource)
			entries, e := os.ReadDir(temp)
			require.NoError(t, e)
			require.Empty(t, entries)
		})
	}
	path := filepath.Join(repo, ".midnight/workflows/report-fixture/workflow.yaml")
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink("elsewhere.yaml", path))
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "symlink")
	for _, pair := range [][2]string{{"main", "report-fixture"}, {"missing", "report-fixture"}, {"main", "missing"}, {"--all", "report-fixture"}, {"main", "../escape"}} {
		_, err := (&Loader{}).Load(context.Background(), "https://github.com/example/project.git", pair[0], pair[1])
		require.ErrorIs(t, err, ErrInvalidSource)
	}
}
func TestLoadInfrastructureFailureAndCancellation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.Join(root, "nonexistent")+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/example/project.git")
	loader := &Loader{TempDir: root}
	_, err := loader.Load(context.Background(), "https://github.com/example/project.git", "main", "test")
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrInvalidSource))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = loader.Load(ctx, "https://github.com/example/project.git", "main", "test")
	require.ErrorIs(t, err, context.Canceled)
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestLoadRejectsSubmoduleWorkflow(t *testing.T) {
	repo, _ := gitFixture(t)
	sha := gitTest(t, repo, "rev-parse", "HEAD")
	path := ".midnight/workflows/report-fixture/workflow.yaml"
	gitTest(t, repo, "rm", "-f", path)
	gitTest(t, repo, "update-index", "--add", "--cacheinfo", "160000", sha, path)
	gitTest(t, repo, "commit", "-m", "submodule")
	_, err := (&Loader{}).Load(context.Background(), "https://github.com/example/project.git", "main", "report-fixture")
	require.ErrorIs(t, err, ErrInvalidSource)
}

func TestLoadCancelsRunningProcessAndCleansUp(t *testing.T) {
	bin := t.TempDir()
	temp := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec /bin/sleep 10\n"), 0700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := (&Loader{TempDir: temp}).Load(ctx, "https://github.com/example/project.git", "main", "test")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 2*time.Second)
	entries, err := os.ReadDir(temp)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestLoadRejectsLegacyFlatWorkflow(t *testing.T) {
	repo, _ := gitFixture(t)
	gitTest(t, repo, "mv", ".midnight/workflows/report-fixture/workflow.yaml", ".midnight/workflows/report-fixture.yaml")
	gitTest(t, repo, "commit", "-m", "legacy layout")
	_, err := (&Loader{}).Load(context.Background(), "https://github.com/example/project.git", "main", "report-fixture")
	require.ErrorIs(t, err, ErrInvalidSource)
}
