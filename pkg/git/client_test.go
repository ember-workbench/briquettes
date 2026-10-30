package git_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	git "github.com/ember-workbench/briquettes/pkg/git"
)

func TestGitClientHasNoBriquettesDefaults(t *testing.T) {
	dir := t.TempDir()
	c := git.Client{Env: []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}}
	if _, err := c.Command(context.Background(), dir, "init", "."); err != nil {
		t.Fatal(err)
	}
	_, err := c.Command(context.Background(), dir, "config", "--get", "user.name")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("unexpected default author: %v", err)
	}
	c.AuthorName, c.AuthorEmail = "Explicit Author", "explicit@example.test"
	name, err := c.Command(context.Background(), dir, "config", "--get", "user.name")
	if err != nil || name != "Explicit Author" {
		t.Fatalf("author = %q, %v", name, err)
	}
	c.Env = append(c.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=example.marker", "GIT_CONFIG_VALUE_0=supplied")
	marker, err := c.Command(context.Background(), dir, "config", "--get", "example.marker")
	if err != nil || marker != "supplied" {
		t.Fatalf("environment = %q, %v", marker, err)
	}
}

func TestGitCommandPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (&git.Client{}).Command(ctx, t.TempDir(), "status")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}

func TestGitCommandRejectsTruncatedData(t *testing.T) {
	dir := t.TempDir()
	c := git.Client{OutputLimit: 8}
	_, err := c.Command(context.Background(), dir, "--version")
	if !errors.Is(err, git.ErrOutputLimit) {
		t.Fatalf("overflow = %v", err)
	}
}

func TestGitValidation(t *testing.T) {
	if !git.ValidCommit(strings.Repeat("a", 40)) || !git.ValidCommit(strings.Repeat("b", 64)) || git.ValidCommit("main") {
		t.Fatal("object-ID validation")
	}
	if !git.ValidBranch("feat/topic") || git.ValidBranch("../topic") || git.ValidBranch("-option") {
		t.Fatal("branch validation")
	}
}
