package gitops

import (
	"context"
	"fmt"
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
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}
