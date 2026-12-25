package kagent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

var errCommandOutputPage = errors.New("command output page full")
var errCommandWaitElapsed = errors.New("command observation wait elapsed")

func commandJSON(value any, err error) (string, error) {
	body, encodeErr := json.Marshal(value)
	if encodeErr != nil {
		return "", errors.Join(err, encodeErr)
	}
	if err != nil {
		return string(body), fmt.Errorf("%w; command state: %s", err, body)
	}
	return string(body), nil
}

// Handles bind provider references to one sandbox. They are routing data, not
// credentials: the application service authorizes the caller on every operation.
func commandHandle(id, process string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(id + "\x00" + process))
}

func commandProcess(id, handle string) (string, error) {
	body, err := base64.RawURLEncoding.DecodeString(handle)
	if err != nil {
		return "", fmt.Errorf("invalid command handle: %w", err)
	}
	sandbox, process, ok := strings.Cut(string(body), "\x00")
	if !ok || sandbox != id || process == "" {
		return "", fmt.Errorf("command handle does not belong to this sandbox")
	}
	return process, nil
}

func commandWait(seconds *int) (time.Duration, error) {
	n := sandboxexec.CommandWaitSeconds
	if seconds != nil {
		n = *seconds
	}
	if n < 0 || n > sandboxexec.CommandWaitSeconds {
		return 0, fmt.Errorf("wait_seconds must be between 0 and %d", sandboxexec.CommandWaitSeconds)
	}
	return time.Duration(n) * time.Second, nil
}

func (c *Tools) startToolCommand(ctx context.Context, id, workspace string, r sandboxexec.BashRequest) (string, error) {
	if _, err := commandWait(r.WaitSeconds); err != nil {
		return "", err
	}
	argv := []string{"bash", "-c", commandScript, commandInvocationName, "bash", "-c", r.Command}
	// Omit Timeout deliberately: the guest owns its existing one-hour watchdog.
	p, err := c.api.StartProcess(ctx, id, &guestpb.StartProcessRequest{Command: argv, Cwd: workspace})
	if err != nil {
		return "", fmt.Errorf("command start not confirmed; it may have started; do not retry automatically: %w", err)
	}
	if p == nil || p.ProcessId == "" {
		return "", fmt.Errorf("command start returned no valid reference; it may have started")
	}
	handle := commandHandle(id, p.ProcessId)
	result, err := c.readToolCommand(ctx, id, sandboxexec.ReadCommandRequest{Handle: handle, WaitSeconds: r.WaitSeconds})
	if err == nil && result.Status == sandboxexec.CommandExited && !result.MoreOutput {
		return commandResult(result.Output, *result.ExitCode, nil)
	}
	return commandJSON(result, err)
}

func (c *Tools) commandStatus(ctx context.Context, id, handle string) (sandboxexec.CommandResult, error) {
	result := sandboxexec.CommandResult{Handle: handle, Status: sandboxexec.CommandUnknown}
	process, err := commandProcess(id, handle)
	if err != nil {
		return result, err
	}
	p, err := c.api.GetProcess(ctx, id, &guestpb.GetProcessRequest{ProcessId: process})
	if status.Code(err) == codes.NotFound {
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("inspect command: %w", err)
	}
	if p == nil {
		return result, fmt.Errorf("missing command status")
	}
	switch p.State {
	case guestpb.ProcessState_PROCESS_STATE_RUNNING:
		result.Status = sandboxexec.CommandRunning
	case guestpb.ProcessState_PROCESS_STATE_EXITED:
		result.Status, result.ExitCode = sandboxexec.CommandExited, &p.ExitCode
	default:
		return result, fmt.Errorf("invalid command state")
	}
	return result, nil
}

func (c *Tools) readToolCommand(ctx context.Context, id string, r sandboxexec.ReadCommandRequest) (sandboxexec.CommandResult, error) {
	result := sandboxexec.CommandResult{Handle: r.Handle, Status: sandboxexec.CommandUnknown, StdoutOffset: r.StdoutOffset, StderrOffset: r.StderrOffset}
	wait, err := commandWait(r.WaitSeconds)
	if err != nil {
		return result, err
	}
	if r.StdoutOffset < 0 || r.StderrOffset < 0 {
		return result, fmt.Errorf("invalid command output offsets")
	}
	observed, err := c.commandStatus(ctx, id, r.Handle)
	if err != nil {
		return result, err
	}
	result.Status, result.ExitCode = observed.Status, observed.ExitCode
	if result.Status == sandboxexec.CommandUnknown {
		return result, nil
	}
	process, err := commandProcess(id, r.Handle)
	if err != nil {
		return result, err
	}
	request := &guestpb.StreamProcessOutputRequest{
		ProcessId: process, StdoutOffset: r.StdoutOffset, StderrOffset: r.StderrOffset, Follow: wait > 0,
	}
	return c.readCommandOutput(ctx, id, request, wait, result)
}

func (c *Tools) readCommandOutput(ctx context.Context, id string, request *guestpb.StreamProcessOutputRequest, wait time.Duration, result sandboxexec.CommandResult) (sandboxexec.CommandResult, error) {
	// Keep the observation timer separate from the RPC deadline. Advertising
	// the wait as an RPC deadline lets the remote/client transport expire before
	// the local context timer, making an ordinary yield look like an I/O failure.
	readCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if wait > 0 {
		timer := time.AfterFunc(wait, func() { cancel(errCommandWaitElapsed) })
		defer timer.Stop()
	}
	page := commandOutputPage{result: result}
	err := c.api.ReadProcessOutput(readCtx, id, request, page.record)
	return page.finish(), commandReadError(ctx, readCtx, err)
}

func commandReadError(ctx, readCtx context.Context, err error) error {
	if errors.Is(err, errCommandOutputPage) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(context.Cause(readCtx), errCommandWaitElapsed) &&
		(errors.Is(err, context.Canceled) || status.Code(err) == codes.Canceled) {
		return nil
	}
	if err == nil {
		return nil
	}
	// Preserve standard context classification even when the transport
	// observes caller cancellation before the local context reports it.
	switch status.Code(err) {
	case codes.Canceled:
		err = errors.Join(err, context.Canceled)
	case codes.DeadlineExceeded:
		err = errors.Join(err, context.DeadlineExceeded)
	}
	return fmt.Errorf("read command output: %w", err)
}

type commandOutputPage struct {
	result  sandboxexec.CommandResult
	output  strings.Builder
	drained bool
}

func (p *commandOutputPage) finish() sandboxexec.CommandResult {
	p.result.Output = strings.ToValidUTF8(p.output.String(), "�")
	if p.result.Status == sandboxexec.CommandExited && !p.drained {
		p.result.MoreOutput = true
	}
	return p.result
}

func (p *commandOutputPage) record(record *guestpb.ProcessOutput) error {
	switch v := record.Output.(type) {
	case *guestpb.ProcessOutput_Stdout:
		return p.append(v.Stdout, &p.result.StdoutOffset)
	case *guestpb.ProcessOutput_Stderr:
		return p.append(v.Stderr, &p.result.StderrOffset)
	case *guestpb.ProcessOutput_Exit:
		if v.Exit == nil {
			return fmt.Errorf("missing command exit status")
		}
		p.result.Status, p.result.ExitCode = sandboxexec.CommandExited, &v.Exit.ExitCode
		p.drained = true
		return nil
	default:
		return fmt.Errorf("unknown command output record")
	}
}

func (p *commandOutputPage) append(data []byte, offset *int64) error {
	keep := min(len(data), sandboxexec.MaxOutputBytes-p.output.Len())
	if keep < len(data) {
		keep = commandOutputBoundary(data, keep)
	}
	p.output.Write(data[:keep])
	if int64(keep) > math.MaxInt64-*offset {
		return fmt.Errorf("command output offset overflow")
	}
	*offset += int64(keep)
	if keep < len(data) {
		p.result.MoreOutput = true
		return errCommandOutputPage
	}
	return nil
}

// Rewind only a valid rune crossing the page boundary. Invalid continuation
// bytes must still advance the native byte cursor.
func commandOutputBoundary(data []byte, keep int) int {
	start := keep
	for start > 0 && keep-start < utf8.UTFMax && !utf8.RuneStart(data[start]) {
		start--
	}
	_, width := utf8.DecodeRune(data[start:])
	if start < keep && width > keep-start {
		return start
	}
	return keep
}

func (c *Tools) cancelToolCommand(ctx context.Context, id string, r sandboxexec.CommandRequest) (sandboxexec.CommandResult, error) {
	result, err := c.commandStatus(ctx, id, r.Handle)
	if err != nil || result.Status != sandboxexec.CommandRunning {
		return result, err
	}
	process, err := commandProcess(id, r.Handle)
	if err != nil {
		return result, err
	}
	if err := c.stopToolCommand(ctx, id, process); err != nil {
		return result, err
	}
	return c.commandStatus(ctx, id, r.Handle)
}
