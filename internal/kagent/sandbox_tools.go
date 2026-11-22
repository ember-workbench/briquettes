package kagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/ember-workbench/briquettes/internal/sandboxexec"
)

const (
	helperExecutableMode = 0755
	helperRequestMode    = 0600
	helperCleanupTimeout = 5 * time.Second
	helperTransportGrace = 10 * time.Second
	helperResultOverhead = 8192
	helperRequestSuffix  = ".json"
)

// PrepareTools installs the packaged helper before a sandbox accepts assignments.
// An interrupted write fails preparation; it never exposes a partially written
// executable to experts. The caller owns any lifecycle retry.
func (c *Client) PrepareTools(ctx context.Context, id string) error {
	if len(c.sandboxTools) == 0 {
		return fmt.Errorf("sandbox helper executable is not configured")
	}
	_, err := c.api.Sandbox.WriteFile(ctx, id, sandboxexec.GuestBinaryPath, helperExecutableMode, bytes.NewReader(c.sandboxTools))
	return err
}

// ExecuteTool executes one helper invocation through the guest's process stream.
// It returns readable output only after an explicit exit. Cancellation terminates
// the guest process group using an independent cleanup context. Starts and writes
// are never automatically retried, including uncertain transport failures.
func (c *Client) ExecuteTool(ctx context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	data, err := json.Marshal(sandboxexec.Request{Workspace: workspace, Operation: operation, Input: input})
	if err != nil {
		return "", err
	}
	if len(data) > sandboxexec.MaxRequestBytes {
		return "", fmt.Errorf("tool request exceeds size limit")
	}
	timeout := time.Duration(sandboxexec.DefaultTimeoutSeconds) * time.Second
	if operation == sandboxexec.Bash {
		var r sandboxexec.BashRequest
		if err := json.Unmarshal(input, &r); err != nil {
			return "", err
		}
		if r.TimeoutSeconds < 0 || r.TimeoutSeconds > sandboxexec.MaxTimeoutSeconds {
			return "", fmt.Errorf("invalid command timeout")
		}
		if r.TimeoutSeconds > 0 {
			timeout = time.Duration(r.TimeoutSeconds) * time.Second
		}
	}
	// Supply an explicit deadline so the client's two-minute default does not
	// shorten a valid ten-minute tool invocation.
	ctx, cancel := context.WithTimeout(ctx, timeout+helperTransportGrace)
	defer cancel()
	requestPath := sandboxexec.RequestPathPrefix + uuid.NewString() + helperRequestSuffix
	if _, err := c.api.Sandbox.WriteFile(ctx, id, requestPath, helperRequestMode, bytes.NewReader(data)); err != nil {
		return "", fmt.Errorf("transfer tool request: %w", err)
	}
	p, err := c.api.Sandbox.StartProcess(ctx, id, &guestpb.StartProcessRequest{Command: []string{sandboxexec.GuestBinaryPath, requestPath}, Cwd: workspace, Timeout: durationpb.New(timeout + helperTransportGrace)})
	if err != nil {
		return "", fmt.Errorf("tool start not confirmed; it may have started: %w", err)
	}
	if p == nil || p.ProcessId == "" {
		return "", fmt.Errorf("tool start returned no process reference; it may have started")
	}
	var out strings.Builder
	exited := false
	code := int32(0)
	err = c.api.Sandbox.ReadProcessOutput(ctx, id, &guestpb.StreamProcessOutputRequest{ProcessId: p.ProcessId, Follow: true}, func(record *guestpb.ProcessOutput) error {
		var data []byte
		switch v := record.Output.(type) {
		case *guestpb.ProcessOutput_Stdout:
			data = v.Stdout
		case *guestpb.ProcessOutput_Stderr:
			data = v.Stderr
		case *guestpb.ProcessOutput_Exit:
			if v.Exit != nil {
				exited = true
				code = v.Exit.ExitCode
			}
		default:
			return fmt.Errorf("unknown helper output record")
		}
		remaining := sandboxexec.MaxOutputBytes + helperResultOverhead - out.Len()
		if remaining > 0 {
			out.Write(data[:min(remaining, len(data))])
		}
		return nil
	})
	result := strings.ToValidUTF8(out.String(), "�")
	if err != nil || !exited {
		cleanupErr := c.stopTool(ctx, id, p.ProcessId)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			err = fmt.Errorf("helper stream ended without exit")
		}
		return result, errors.Join(fmt.Errorf("execute sandbox tool: %w", err), cleanupErr)
	}
	if code != 0 {
		return result, fmt.Errorf("sandbox helper exited with code %d: %s", code, result)
	}
	return result, nil
}

func (c *Client) stopTool(ctx context.Context, id, process string) error {
	// SIGTERM lets the helper cancel its child command's own process group.
	// Confirm exit before returning; an unresponsive helper gets SIGKILL.
	var lastErr error
	for _, signal := range []guestpb.Signal{guestpb.Signal_SIGNAL_TERM, guestpb.Signal_SIGNAL_KILL} {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), helperCleanupTimeout)
		_, err := c.api.Sandbox.SignalProcess(cleanup, id, &guestpb.SignalProcessRequest{ProcessId: process, Signal: signal})
		exited := false
		if err == nil {
			err = c.api.Sandbox.ReadProcessOutput(cleanup, id, &guestpb.StreamProcessOutputRequest{ProcessId: process, Follow: true}, func(record *guestpb.ProcessOutput) error {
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
	return fmt.Errorf("sandbox tool termination could not be confirmed: %w", lastErr)
}
