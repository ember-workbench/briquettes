// Package git provides context-bound Git commands and Git reference validation.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/ember-workbench/briquettes/pkg/process"
)

const (
	// DefaultOutputLimit bounds Git stdout that callers consume as command data.
	DefaultOutputLimit = 1024 * 1024
	// DefaultDiagnosticLimit bounds retained stderr used to explain a failed Git command.
	DefaultDiagnosticLimit = 64 * 1024
)

// ErrOutputLimit identifies command data that exceeded the configured output bound.
var ErrOutputLimit = errors.New("git command output exceeds limit")

// Client has no application author, host, workspace or publication policy.
// Its configuration is immutable while commands are running.
type Client struct {
	Env                     []string
	AuthorName, AuthorEmail string
	OutputLimit             int
}

// Command returns trimmed stdout. Output overflow fails explicitly instead of
// returning truncated repository data. Exit errors remain discoverable with As.
func (c *Client) Command(ctx context.Context, directory string, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(args) == 0 {
		return "", errors.New("git command needs arguments")
	}
	flags := make([]string, 0)
	if c.AuthorName != "" {
		flags = append(flags, "-c", "user.name="+c.AuthorName)
	}
	if c.AuthorEmail != "" {
		flags = append(flags, "-c", "user.email="+c.AuthorEmail)
	}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Dir = directory
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), c.Env...)
	limit := c.OutputLimit
	if limit <= 0 {
		limit = DefaultOutputLimit
	}
	stdout, stderr := boundedOutput{limit: limit}, boundedOutput{limit: DefaultDiagnosticLimit}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := process.Run(ctx, cmd)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		err = errors.Join(err, ErrOutputLimit)
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

type boundedOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

// Write retains bounded command output and records whether bytes exceeded the limit.
func (b *boundedOutput) Write(data []byte) (int, error) {
	n := len(data)
	remaining := b.limit - b.buffer.Len()
	if n > remaining {
		b.overflow = true
		data = data[:remaining]
	}
	_, _ = b.buffer.Write(data)
	return n, nil
}

// String returns the retained command output.
func (b *boundedOutput) String() string { return b.buffer.String() }
