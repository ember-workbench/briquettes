// Package githubci inspects reported GitHub checks and statuses through gh.
// It does not invoke agents, mutate repositories, or sleep while waiting;
// pending outcomes are polled by the Temporal workflow.
package githubci

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"go.temporal.io/sdk/temporal"
)

// Commander isolates the external gh process boundary so API responses and
// transport failures can be tested without live GitHub access.
type Commander interface {
	Output(context.Context, ...string) ([]byte, error)
}

// Client decodes GitHub CLI responses and classifies authentication and request failures.
type Client struct{ Command Commander }

// CLI invokes gh directly with argv, preserving caller-supplied text as data.
// GitHub authentication comes from the worker environment, separate from Git proxy auth.
type CLI struct {
	Binary      string
	Environment []string
}

// Output invokes gh with explicit arguments and preserves caller cancellation.
func (c CLI) Output(ctx context.Context, args ...string) ([]byte, error) {
	binary := c.Binary
	if binary == "" {
		binary = "gh"
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = append(os.Environ(), c.Environment...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("gh: %w: %.2048s", err, stderr.String())
	}
	return output, nil
}

func (c *Client) read(ctx context.Context, out any, args ...string) error {
	data, err := c.Command.Output(ctx, args...)
	if err != nil {
		message := strings.ToLower(err.Error())
		rateLimited := strings.Contains(message, "rate limit") || strings.Contains(message, "429")
		if !rateLimited && (strings.Contains(message, "401") || strings.Contains(message, "403") || strings.Contains(message, "404") || strings.Contains(message, "422") || strings.Contains(message, "gh auth login")) {
			return temporal.NewNonRetryableApplicationError("GitHub access or workflow configuration failed", "GitHubConfiguration", err)
		}
		return err
	}
	if len(data) > maxResponseBytes {
		return temporal.NewNonRetryableApplicationError("GitHub response exceeds 16 MiB", "InvalidGitHubResponse", nil)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode gh JSON: %w", err)
	}
	return nil
}

// maxResponseBytes bounds decoded GitHub CLI JSON for CI operations.
const maxResponseBytes = 16 * 1024 * 1024

// EnvCommand selects the GitHub CLI executable in the worker composition root.
const EnvCommand = "GH_COMMAND"
