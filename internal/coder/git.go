package coder

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func git(ctx context.Context, repo string, args ...string) (string, error) {
	args = append([]string{"-c", "user.name=Factory", "-c", "user.email=factory@localhost"}, args...)
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = repo
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git failed: %w: %s", err, output)
	}
	return strings.TrimSpace(string(output)), nil
}
