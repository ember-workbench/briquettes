package kagent

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/kagent-dev/kagent/go/api/client"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

const (
	commandInvocationName = "mr-sandbox-command"
	commandCleanupTimeout = 5 * time.Second
	commandTransportGrace = 10 * time.Second
	commandRequestTimeout = time.Duration(sandboxexec.CommandWaitSeconds)*time.Second + commandTransportGrace
	commandOutputMarker   = "\n[output truncated; redirect output to a file for the full result]"
	fileUtilityTimeout    = time.Duration(sandboxexec.DefaultTimeoutSeconds) * time.Second
)

//go:embed scripts/command.sh
var commandScript string

// Tools runs file and process operations inside a prepared checkout.
type Tools struct{ api *client.SandboxClient }

// NewTools borrows the caller's sandbox client for guest operations.
func NewTools(api *client.SandboxClient) *Tools { return &Tools{api: api} }

// ExecuteTool implements the agent-facing operation through kagent's existing
// file and process primitives. It uploads no executable or instruction files.
// File utilities wait for exit and clean up on cancellation. Shell commands
// remain independently observable after a bounded wait or interrupted request.
func (c *Tools) ExecuteTool(ctx context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	if len(input) > sandboxexec.MaxRequestBytes {
		return "", fmt.Errorf("tool request exceeds size limit")
	}
	switch operation {
	case sandboxexec.Bash, sandboxexec.ReadCommand, sandboxexec.CancelCommand:
		ctx, cancel := context.WithTimeout(ctx, commandRequestTimeout)
		defer cancel()
		return c.executeCommandTool(ctx, id, workspace, operation, input)
	default:
		return c.executeFileTool(ctx, id, workspace, operation, input)
	}
}

func (c *Tools) executeFileTool(ctx context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	switch operation {
	case sandboxexec.ReadFile:
		var r sandboxexec.ReadRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		return c.readToolFile(ctx, id, workspace, r)
	case sandboxexec.WriteFile:
		var r sandboxexec.WriteRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		return c.writeToolFile(ctx, id, workspace, r)
	case sandboxexec.EditFile:
		var r sandboxexec.EditRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		return c.editToolFile(ctx, id, workspace, r)
	case sandboxexec.ListFiles:
		return c.listToolFiles(ctx, id, workspace, input)
	case sandboxexec.GrepFile:
		return c.grepToolFiles(ctx, id, workspace, input)
	default:
		return "", fmt.Errorf("unknown sandbox operation %q", operation)
	}
}

func (c *Tools) executeCommandTool(ctx context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	switch operation {
	case sandboxexec.Bash:
		var r sandboxexec.BashRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		if strings.TrimSpace(r.Command) == "" {
			return "Error: No command provided", nil
		}
		return c.startToolCommand(ctx, id, workspace, r)
	case sandboxexec.ReadCommand:
		var r sandboxexec.ReadCommandRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		result, err := c.readToolCommand(ctx, id, r)
		return commandJSON(result, err)
	case sandboxexec.CancelCommand:
		var r sandboxexec.CommandRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		result, err := c.cancelToolCommand(ctx, id, r)
		return commandJSON(result, err)
	default:
		return "", fmt.Errorf("unknown sandbox operation %q", operation)
	}
}

func (c *Tools) listToolFiles(ctx context.Context, id, workspace string, input json.RawMessage) (string, error) {
	var r sandboxexec.ListRequest
	if err := json.Unmarshal(input, &r); err != nil {
		return "", err
	}
	if strings.TrimSpace(r.Path) == "" {
		r.Path = "."
	}
	p, err := toolPath(workspace, r.Path)
	if err != nil {
		return "", err
	}
	out, code, err := c.runToolCommand(ctx, id, workspace, []string{"ls", "-lAp", "--", p}, fileUtilityTimeout)
	return commandResult(out, code, err)
}

func (c *Tools) grepToolFiles(ctx context.Context, id, workspace string, input json.RawMessage) (string, error) {
	var r sandboxexec.GrepRequest
	if err := json.Unmarshal(input, &r); err != nil {
		return "", err
	}
	if strings.TrimSpace(r.Pattern) == "" {
		return "Error: No pattern provided", nil
	}
	p, err := toolPath(workspace, r.Path)
	if err != nil {
		return "", err
	}
	argv := []string{"grep", "-nHE"}
	if r.Recursive {
		argv = append(argv, "-r")
	}
	if r.IgnoreCase {
		argv = append(argv, "-i")
	}
	argv = append(argv, "--", r.Pattern, p)
	out, code, err := c.runToolCommand(ctx, id, workspace, argv, fileUtilityTimeout)
	if err == nil && code == 1 {
		return "no matches found", nil
	}
	return commandResult(out, code, err)
}

func commandResult(out string, code int32, err error) (string, error) {
	if err != nil {
		return out, fmt.Errorf("%w\n%s", err, out)
	}
	if code != 0 {
		return fmt.Sprintf("Error: command failed with exit code %d\n%s", code, out), nil
	}
	if out == "" {
		return "Command completed successfully.", nil
	}
	return out, nil
}

func (c *Tools) runToolCommand(ctx context.Context, id, workspace string, argv []string, timeout time.Duration) (string, int32, error) {
	// Explicit deadlines preserve requests longer than the API client's default.
	ctx, cancel := context.WithTimeout(ctx, timeout+commandTransportGrace)
	defer cancel()
	command := append([]string{"bash", "-c", commandScript, commandInvocationName}, argv...)
	p, err := c.api.StartProcess(ctx, id, &guestpb.StartProcessRequest{Command: command, Cwd: workspace, Timeout: durationpb.New(timeout)})
	if err != nil {
		return "", 0, fmt.Errorf("command start not confirmed; it may have started: %w", err)
	}
	if p == nil || p.ProcessId == "" {
		return "", 0, fmt.Errorf("command start returned no process reference; it may have started")
	}
	var captured utilityOutput
	request := &guestpb.StreamProcessOutputRequest{ProcessId: p.ProcessId, Follow: true}
	err = c.api.ReadProcessOutput(ctx, id, request, captured.record)
	out := captured.text()
	if err != nil || !captured.exited {
		err = c.interruptedCommand(ctx, id, p.ProcessId, err)
	}
	return out, captured.code, err
}

type utilityOutput struct {
	captured  strings.Builder
	truncated bool
	exited    bool
	code      int32
}

func (o *utilityOutput) record(record *guestpb.ProcessOutput) error {
	var data []byte
	switch v := record.Output.(type) {
	case *guestpb.ProcessOutput_Stdout:
		data = v.Stdout
	case *guestpb.ProcessOutput_Stderr:
		data = v.Stderr
	case *guestpb.ProcessOutput_Exit:
		if v.Exit != nil {
			o.exited = true
			o.code = v.Exit.ExitCode
		}
		return nil
	default:
		return fmt.Errorf("unknown process output record")
	}
	keep := min(len(data), sandboxexec.MaxOutputBytes-o.captured.Len())
	o.captured.Write(data[:keep])
	o.truncated = o.truncated || keep < len(data)
	return nil
}

func (o *utilityOutput) text() string {
	out := strings.TrimSpace(strings.ToValidUTF8(o.captured.String(), "�"))
	if o.truncated {
		return out + commandOutputMarker
	}
	return out
}

func (c *Tools) interruptedCommand(ctx context.Context, id, process string, err error) error {
	cleanupErr := c.stopToolCommand(ctx, id, process)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		err = fmt.Errorf("process stream ended without exit")
	}
	return errors.Join(fmt.Errorf("command interrupted: %w", err), cleanupErr)
}

func (c *Tools) stopToolCommand(ctx context.Context, id, process string) error {
	var lastErr error
	for _, signal := range []guestpb.Signal{guestpb.Signal_SIGNAL_TERM, guestpb.Signal_SIGNAL_KILL} {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandCleanupTimeout)
		_, err := c.api.SignalProcess(cleanup, id, &guestpb.SignalProcessRequest{ProcessId: process, Signal: signal})
		exited := false
		if err == nil {
			err = c.api.ReadProcessOutput(cleanup, id, &guestpb.StreamProcessOutputRequest{ProcessId: process, Follow: true}, func(record *guestpb.ProcessOutput) error {
				if v, ok := record.Output.(*guestpb.ProcessOutput_Exit); ok && v.Exit != nil {
					exited = true
				}
				return nil
			})
		}
		cancel()
		if err == nil && exited {
			return nil
		}
		if err == nil {
			err = fmt.Errorf("cleanup stream ended without exit")
		}
		lastErr = err
	}
	return fmt.Errorf("command termination could not be confirmed: %w", lastErr)
}
