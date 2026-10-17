package gitops

import (
	"bytes"
	"context"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/process"
	"os"
	"os/exec"
	"strings"
)

func (a *Activities) git(ctx context.Context, repo string, extraEnv []string, args ...string) (string, error) {
	name, email := a.AuthorName, a.AuthorEmail
	if name == "" {
		name = "Factory"
	}
	if email == "" {
		email = "factory@localhost"
	}
	flags := []string{"-c", "user.name=" + name, "-c", "user.email=" + email, "-c", "core.hooksPath=/dev/null"}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = repo
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), a.GitEnv...)
	cmd.Env = append(cmd.Env, extraEnv...)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	err := process.Run(ctx, cmd)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(output.String()))
	}
	return strings.TrimSpace(output.String()), nil
}
