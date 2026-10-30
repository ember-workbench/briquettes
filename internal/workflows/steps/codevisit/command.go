package codevisit

import (
	"context"
	"errors"
	"os/exec"

	"github.com/ember-workbench/briquettes/pkg/git"
)

func (c *Client) git(ctx context.Context, repo string, args ...string) (string, error) {
	name, email := c.AuthorName, c.AuthorEmail
	if name == "" {
		name = defaultAuthorName
	}
	if email == "" {
		email = defaultAuthorEmail
	}
	client := git.Client{Env: c.GitEnv, AuthorName: name, AuthorEmail: email}
	return client.Command(ctx, repo, append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
}

const (
	defaultAuthorName  = "Factory"
	defaultAuthorEmail = "factory@localhost"
)

func gitExitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}
