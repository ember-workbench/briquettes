package sandboxes

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"path"
	"time"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Resolver finds the sandbox associated with the owning foreman or a recorded expert conversation.
type Resolver interface {
	ResolveSandbox(context.Context, workitems.Attribution) (Binding, error)
}

// Runtime supplies file and process I/O independently of the execution provider.
// Its creator owns transport connections. Reads must honor cancellation.
type Runtime interface {
	Get(context.Context, string) (RuntimeSandbox, error)
	StartProcess(context.Context, string, StartRequest) (Process, error)
	GetProcess(context.Context, string, string) (Process, error)
	KillProcess(context.Context, string, string) (Process, error)
	ReadOutputs(context.Context, string, OutputRequest) (Outputs, error)
	ReadFile(context.Context, string, string, io.Writer) error
	WriteFile(context.Context, string, string, uint32, io.Reader) (int64, error)
}

// Service resolves each call independently to an assigned shared sandbox.
// It owns no connections or background state; the composition root owns dependencies.
type Service struct {
	Runtime  Runtime
	Resolver Resolver
}

func (s *Service) binding(ctx context.Context, caller workitems.Attribution, ready bool) (Binding, error) {
	if s == nil || s.Runtime == nil || s.Resolver == nil {
		return Binding{}, workitems.ErrUnavailable
	}
	b, err := s.Resolver.ResolveSandbox(ctx, caller)
	if err != nil {
		return b, err
	}
	if !ready {
		return b, nil
	}
	if b.Status != StatusReady || b.SandboxID == "" {
		return b, fmt.Errorf("sandbox is not ready: %w", workitems.ErrInvalid)
	}
	live, err := s.Runtime.Get(ctx, b.SandboxID)
	if err != nil {
		return b, err
	}
	if live.State != StatusReady || live.Operation != "" || !live.ExpiresAt.After(time.Now()) {
		return b, fmt.Errorf("sandbox unavailable or expired: %w", workitems.ErrUnavailable)
	}
	return b, nil
}

// GetSandbox reports preparation status and checks live expiration after readiness.
func (s *Service) GetSandbox(ctx context.Context, caller workitems.Attribution) (Snapshot, error) {
	b, err := s.binding(ctx, caller, false)
	if err != nil {
		return Snapshot{}, err
	}
	result := Snapshot{Status: b.Status, ExpiresAt: b.ExpiresAt, Error: b.Error}
	if b.Status == StatusReady {
		live, err := s.Runtime.Get(ctx, b.SandboxID)
		if err != nil {
			return result, err
		}
		result.ExpiresAt = &live.ExpiresAt
		if !live.ExpiresAt.After(time.Now()) {
			result.Status = StatusExpired
		} else if live.State != StatusReady || live.Operation != "" {
			result.Status = StatusFailed
		}
	}
	return result, nil
}
func sandboxPath(base, name string) string {
	if path.IsAbs(name) {
		return path.Clean(name)
	}
	return path.Join(base, name)
}

// StartProcess launches a command once in the caller's sandbox. Errors do not prove it did not start.
func (s *Service) StartProcess(ctx context.Context, r StartRequest, caller workitems.Attribution) (Process, error) {
	if err := validateStart(r); err != nil {
		return Process{}, err
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return Process{}, err
	}
	r.CWD = sandboxPath(b.CheckoutPath, r.CWD)
	return s.Runtime.StartProcess(ctx, b.SandboxID, r)
}

// GetProcess reads a process only within the caller's currently assigned sandbox.
func (s *Service) GetProcess(ctx context.Context, r ProcessRequest, caller workitems.Attribution) (Process, error) {
	if err := validateProcess(r.ProcessID); err != nil {
		return Process{}, err
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return Process{}, err
	}
	return s.Runtime.GetProcess(ctx, b.SandboxID, r.ProcessID)
}

// KillProcess sends a kill request within the shared sandbox; experts share its process authority.
func (s *Service) KillProcess(ctx context.Context, r ProcessRequest, caller workitems.Attribution) (Process, error) {
	if err := validateProcess(r.ProcessID); err != nil {
		return Process{}, err
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return Process{}, err
	}
	return s.Runtime.KillProcess(ctx, b.SandboxID, r.ProcessID)
}

// ReadOutputs returns one bounded page of currently available process output.
func (s *Service) ReadOutputs(ctx context.Context, r OutputRequest, caller workitems.Attribution) (Outputs, error) {
	if err := validateProcess(r.ProcessID); err != nil {
		return Outputs{}, err
	}
	if r.StdoutOffset < 0 || r.StderrOffset < 0 {
		return Outputs{}, workitems.ErrInvalid
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return Outputs{}, err
	}
	return s.Runtime.ReadOutputs(ctx, b.SandboxID, r)
}

// ReadFile streams a numbered text page. Canceling or finishing the page closes the transfer.
func (s *Service) ReadFile(ctx context.Context, r ReadRequest, caller workitems.Attribution) (FilePage, error) {
	if err := validatePath(r.Path); err != nil {
		return FilePage{}, err
	}
	if r.Offset < 0 || r.Limit < 0 || r.Limit > MaxPageLines {
		return FilePage{}, workitems.ErrInvalid
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return FilePage{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := s.Runtime.ReadFile(ctx, b.SandboxID, sandboxPath(b.CheckoutPath, r.Path), writer)
		_ = writer.CloseWithError(err)
	}()
	page, err := ReadTextPage(reader, max(r.Offset, 1), r.Limit)
	cancel()
	_ = reader.Close()
	<-done
	return page, err
}

// WriteFile validates bounded base64 data and replaces the selected sandbox file.
// A failed write can leave partial content; it is not automatically repeated.
func (s *Service) WriteFile(ctx context.Context, r WriteRequest, caller workitems.Attribution) (Written, error) {
	if err := validatePath(r.Path); err != nil {
		return Written{}, err
	}
	if r.Mode > maxFileMode || len(r.DataBase64) > base64.StdEncoding.EncodedLen(MaxToolBytes) {
		return Written{}, workitems.ErrInvalid
	}
	data, err := base64.StdEncoding.DecodeString(r.DataBase64)
	if err != nil || len(data) > MaxToolBytes {
		return Written{}, fmt.Errorf("invalid or oversized file data: %w", workitems.ErrInvalid)
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return Written{}, err
	}
	n, err := s.Runtime.WriteFile(ctx, b.SandboxID, sandboxPath(b.CheckoutPath, r.Path), r.Mode, bytes.NewReader(data))
	if err == nil && n != int64(len(data)) {
		err = io.ErrShortWrite
	}
	return Written{BytesWritten: n}, err
}
