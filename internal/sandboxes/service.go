package sandboxes

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"text/template"
	"time"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Client checks the live state of an assigned sandbox.
type Client interface {
	Get(context.Context, string) (RuntimeSandbox, error)
}

// Tools executes requests in an authorized checkout.
type Tools interface {
	ExecuteTool(context.Context, string, string, string, json.RawMessage) (string, error)
}

// Dependencies supplies caller-owned dependencies for sandbox access and preparation requests.
type Dependencies struct {
	Transactions Transactions
	Queue        jobs.Scheduler
	Teams        Assignments
	Client       Client
	Tools        Tools
	Repository   Store
}

// Service admits preparation and checks access for sandbox tools.
type Service struct{ deps Dependencies }

// NewService wires sandbox access and preparation requests using the supplied dependencies.
func NewService(deps Dependencies) *Service { return &Service{deps: deps} }

// RequestSandbox schedules preparation once and returns the retained status on retries.
func (s *Service) RequestSandbox(ctx context.Context, id workitems.ID) (RequestResponse, error) {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return RequestResponse{}, err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if !open {
		return RequestResponse{}, apperr.ErrInvalid
	}
	if err := s.deps.Teams.AuthorizeForeman(ctx, id); err != nil {
		return RequestResponse{}, err
	}
	state, _, err := s.deps.Repository.GetStatus(ctx, id)
	if errors.Is(err, apperr.ErrNotFound) {
		return RequestResponse{}, apperr.ErrInvalid
	}
	if err != nil {
		return RequestResponse{}, err
	}
	if state.BeginPreparation() {
		if err := s.deps.Repository.UpdateStatus(ctx, id, state); err != nil {
			return RequestResponse{}, err
		}
		if err := s.deps.Queue.Insert(ctx, jobs.PrepareSandbox{ItemID: string(id)}); err != nil {
			return RequestResponse{}, err
		}
		if err := s.deps.Transactions.Commit(ctx); err != nil {
			return RequestResponse{}, err
		}
	}
	return RequestResponse{Status: state.Status, Error: state.Error}, nil
}

func (s *Service) binding(ctx context.Context, sessionID string, ready bool) (Binding, error) {
	if s == nil || s.deps.Client == nil || s.deps.Repository == nil {
		return Binding{}, apperr.ErrUnavailable
	}
	b, err := s.deps.Repository.GetBySession(ctx, sessionID)
	if err != nil {
		return b, err
	}
	if !ready {
		return b, nil
	}
	if b.Status != StatusPrepared || b.SandboxID == "" {
		return b, fmt.Errorf("sandbox is not ready: %w", apperr.ErrInvalid)
	}
	live, err := s.deps.Client.Get(ctx, string(b.SandboxID))
	if err != nil {
		return b, err
	}
	if live.State != RuntimeReady || live.Operation != "" || !live.ExpiresAt.After(time.Now()) {
		return b, fmt.Errorf("sandbox unavailable or expired: %w", apperr.ErrUnavailable)
	}
	return b, nil
}

// GetSandbox reports lifecycle status and checks live availability after preparation.
func (s *Service) GetSandbox(ctx context.Context, sessionID string) (Snapshot, error) {
	b, err := s.binding(ctx, sessionID, false)
	if err != nil {
		return Snapshot{}, err
	}
	result := Snapshot{Status: b.Status, ExpiresAt: b.ExpiresAt, Error: b.Error}
	if b.Status == StatusPrepared {
		live, err := s.deps.Client.Get(ctx, string(b.SandboxID))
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
func (s *Service) Execute(ctx context.Context, operation string, input json.RawMessage, sessionID string) (string, error) {
	switch operation {
	case sandboxexec.ReadFile, sandboxexec.WriteFile, sandboxexec.EditFile, sandboxexec.ListFiles, sandboxexec.GrepFile, sandboxexec.Bash, sandboxexec.ReadCommand, sandboxexec.CancelCommand:
	default:
		return "", apperr.ErrInvalid
	}
	if len(input) > sandboxexec.MaxRequestBytes || !json.Valid(input) {
		return "", apperr.ErrInvalid
	}
	b, err := s.binding(ctx, sessionID, true)
	if err != nil {
		return "", err
	}
	if s.deps.Tools == nil {
		return "", apperr.ErrUnavailable
	}
	return s.deps.Tools.ExecuteTool(ctx, string(b.SandboxID), b.CheckoutPath, operation, input)
}

//go:embed prompts/sandbox-*.txt
var sandboxNotices embed.FS

// BuildForemanNotification builds the message only while the sandbox's work item is open.
// The message ID remains stable across retries of the same outcome.
func (s *Service) BuildForemanNotification(ctx context.Context, id workitems.ID) (messageID, message string, err error) {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return "", "", err
	}
	defer s.deps.Transactions.Rollback(ctx)
	if !open {
		return "", "", nil
	}
	state, repo, err := s.deps.Repository.GetStatus(ctx, id)
	if err != nil || state.Status == "" {
		return "", "", err
	}
	if state.ExpireReadiness(time.Now()) {
		if err := s.deps.Repository.UpdateStatus(ctx, id, state); err != nil {
			return "", "", err
		}
	}
	if err := s.deps.Transactions.Commit(ctx); err != nil {
		return "", "", err
	}
	message, err = sandboxNotice(string(id), repo, state.Status)
	return string(id) + "/sandbox-outcome/" + string(state.Status), message, err
}

func sandboxNotice(id, repository string, status Status) (string, error) {
	path := "prompts/sandbox-" + string(status) + ".txt"
	body, err := sandboxNotices.ReadFile(path)
	if err != nil {
		return "", err
	}
	t, err := template.New(path).Parse(string(body))
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	err = t.Execute(&out, struct{ ID, Repository string }{id, repository})
	return out.String(), err
}

// Reserve freezes the template in the caller's creation transaction.
func (s *Service) Reserve(ctx context.Context, id workitems.ID, template workitems.SandboxTemplateBinding) error {
	return s.deps.Repository.Create(ctx, id, template)
}

// RequestCleanup records deletion and its job in the caller's closure transaction.
func (s *Service) RequestCleanup(ctx context.Context, id workitems.ID) error {
	state, _, err := s.deps.Repository.GetStatus(ctx, id)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !state.BeginCleanup() {
		return nil
	}
	if err := s.deps.Repository.UpdateStatus(ctx, id, state); err != nil {
		return err
	}
	return s.deps.Queue.Insert(ctx, jobs.DeleteSandbox{ItemID: string(id)})
}
