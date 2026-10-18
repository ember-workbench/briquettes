package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/ember-workbench/briquettes/internal/process"
)

func (c *Client) git(ctx context.Context, repo string, args ...string) (string, error) {
	name, email := c.AuthorName, c.AuthorEmail
	if name == "" {
		name = "Factory"
	}
	if email == "" {
		email = "factory@localhost"
	}
	flags := []string{"-c", "user.name=" + name, "-c", "user.email=" + email, "-c", "core.hooksPath=/dev/null"}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = repo
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), c.GitEnv...)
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

func gitExitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}
