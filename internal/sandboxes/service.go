package sandboxes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/sandboxexec"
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
	ExecuteTool(context.Context, string, string, string, json.RawMessage) (string, error)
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
	if b.Status != StatusPrepared || b.SandboxID == "" {
		return b, fmt.Errorf("sandbox is not ready: %w", workitems.ErrInvalid)
	}
	live, err := s.Runtime.Get(ctx, b.SandboxID)
	if err != nil {
		return b, err
	}
	if live.State != RuntimeReady || live.Operation != "" || !live.ExpiresAt.After(time.Now()) {
		return b, fmt.Errorf("sandbox unavailable or expired: %w", workitems.ErrUnavailable)
	}
	return b, nil
}

// GetSandbox reports lifecycle status and checks live availability after preparation.
func (s *Service) GetSandbox(ctx context.Context, caller workitems.Attribution) (Snapshot, error) {
	b, err := s.binding(ctx, caller, false)
	if err != nil {
		return Snapshot{}, err
	}
	result := Snapshot{Status: b.Status, ExpiresAt: b.ExpiresAt, Error: b.Error}
	if b.Status == StatusPrepared {
		live, err := s.Runtime.Get(ctx, b.SandboxID)
		if err != nil {
			return result, err
		}
		result.ExpiresAt = &live.ExpiresAt
		if !live.ExpiresAt.After(time.Now()) {
			result.Status = StatusError
			result.Error = "Sandbox expired."
		} else if live.State != RuntimeReady || live.Operation != "" {
			result.Status = StatusError
			result.Error = "Sandbox runtime is unavailable."
		}
	}
	return result, nil
}

// Execute performs one operation in the caller's assigned sandbox. Shell
// commands may outlive the request; reads and cancellation resolve the same
// live sandbox on every call, independently of the Briquettes replica serving it.
func (s *Service) Execute(ctx context.Context, operation string, input json.RawMessage, caller workitems.Attribution) (string, error) {
	switch operation {
	case sandboxexec.ReadFile, sandboxexec.WriteFile, sandboxexec.EditFile, sandboxexec.ListFiles, sandboxexec.GrepFile, sandboxexec.Bash, sandboxexec.ReadCommand, sandboxexec.CancelCommand:
	default:
		return "", workitems.ErrInvalid
	}
	if len(input) > sandboxexec.MaxRequestBytes || !json.Valid(input) {
		return "", workitems.ErrInvalid
	}
	b, err := s.binding(ctx, caller, true)
	if err != nil {
		return "", err
	}
	return s.Runtime.ExecuteTool(ctx, b.SandboxID, b.CheckoutPath, operation, input)
}
