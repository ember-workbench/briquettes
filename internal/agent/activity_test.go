package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type fakeHarness struct {
	requests []harness.Request
	fail     bool
	response string
}

func (f *fakeHarness) Run(_ context.Context, r harness.Request) (string, error) {
	f.requests = append(f.requests, r)
	if r.ResultContract == "implementation" {
		data, _ := os.ReadFile(filepath.Join(r.Repo, "partial.txt"))
		if len(f.requests) > 1 && string(data) != "unfinished" {
			return "", errors.New("partial work lost")
		}
		os.WriteFile(filepath.Join(r.Repo, "partial.txt"), []byte("unfinished"), 0600)
	}
	if f.fail {
		f.fail = false
		return "", errors.New("interrupted")
	}
	if f.response != "" {
		return f.response, nil
	}
	return `{"summary":"implemented","commit_message":"fix: task"}`, nil
}

func agentFixture(t *testing.T) (*Activities, *fakeHarness, contracts.ImplementationInput) {
	t.Helper()
	manager, _ := workspace.New(t.TempDir(), "coder")
	store, _ := artifact.New(t.TempDir())
	fake := &fakeHarness{}
	persona := contracts.PersonaDescriptor{ID: "coder", Revision: "1", Instructions: "Implement carefully", ResultContracts: []string{"implementation", "report"}}
	a := &Activities{Harness: fake, Workspaces: manager, Artifacts: store, Persona: persona}
	input := contracts.ImplementationInput{Invocation: contracts.Invocation{JobID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "flow"}, AgentIdentity: contracts.AgentIdentity{PersonaID: "coder", PersonaRevision: "1"}, AgentContext: contracts.AgentContext{PersonaInstructions: persona.Instructions, Instructions: "Implement", Task: "fix slugify", IssueURL: "https://trollee.example/issues/123", ResultContract: "implementation"}}
	return a, fake, input
}

func TestAgentLostReplyUsesReceipt(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	first, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.requests) != 1 || first.Candidate != second.Candidate || second.CommitMessage != "fix: task" {
		t.Fatal("agent was repeated", first, second, len(fake.requests))
	}
}

func TestRevisionFreshContext(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	fake.fail = true
	if _, err := a.Implement(context.Background(), input); err == nil {
		t.Fatal("missing injected failure")
	}
	result, err := a.Implement(context.Background(), input)
	if err != nil || result.Candidate.Commit == "" {
		t.Fatal(result, err)
	}
	input.Visit = 2
	input.Feedback = "current rejection"
	if _, err := a.Implement(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	requests := fake.requests
	if len(requests) != 3 || requests[0].Repo != requests[2].Repo || requests[0].SessionDir == requests[1].SessionDir {
		t.Fatal("lost workspace/session boundary")
	}
	if !strings.Contains(requests[2].Prompt, "current rejection") || !strings.Contains(requests[2].Prompt, input.IssueURL) || strings.Contains(requests[0].Prompt, "current rejection") {
		t.Fatal("wrong explicit prompt context")
	}
}

func TestReportDoesNotRequireGit(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"summary":"triaged","report":"investigation details"}`
	report := contracts.ReportInput{Invocation: input.Invocation, AgentIdentity: input.AgentIdentity, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	result, err := a.Report(context.Background(), report)
	if err != nil || result.Report.ID == "" {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(fake.requests[0].Repo, ".git")); !os.IsNotExist(err) {
		t.Fatal("report required a repository")
	}
}

func TestAgentRejectsWrongPersonaAndMessage(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	input.PersonaRevision = "2"
	if _, err := a.Implement(context.Background(), input); err == nil {
		t.Fatal("wrong persona accepted")
	}
	input.PersonaRevision = "1"
	fake.response = `{"summary":"done"}`
	if _, err := a.Implement(context.Background(), input); err == nil {
		t.Fatal("missing commit message accepted")
	}
}

type stubReader struct{}

func (stubReader) Materialize(_ context.Context, _ string, _ contracts.CandidateRef, dest string) error {
	return os.WriteFile(filepath.Join(dest, "candidate.txt"), []byte("reviewed"), 0600)
}

func TestReviewValidatesDecisionAndCandidateChecks(t *testing.T) {
	a, fake, input := agentFixture(t)
	a.Persona.ResultContracts = []string{"review"}
	a.Candidates = stubReader{}
	review := contracts.AgentReviewInput{Invocation: input.Invocation, AgentIdentity: input.AgentIdentity, AgentContext: input.AgentContext}
	review.StepID = "review"
	review.ResultContract = "review"
	review.Candidate = &contracts.CandidateRef{Commit: "candidate"}
	review.Checks = &contracts.CICheckReport{Status: "passed", CandidateCommit: "other"}
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("mismatched CI accepted")
	}
	review.Checks.CandidateCommit = "candidate"
	for _, response := range []string{`{"summary":"reviewed","approved":false,"feedback":""}`, `{"summary":"reviewed","feedback":"fix"}`, `not json`} {
		fake.response = response
		if _, err := a.Review(context.Background(), review); err == nil {
			t.Fatal("invalid decision accepted", response)
		}
	}
	fake.response = `{"summary":"reviewed","approved":false,"feedback":"fix correctness"}`
	out, err := a.Review(context.Background(), review)
	if err != nil || out.Outcome != "changes_requested" {
		t.Fatal(out, err)
	}
	if !fake.requests[len(fake.requests)-1].ReadOnly {
		t.Fatal("review requested write access")
	}
}

type replacingReader struct{}

func (replacingReader) Materialize(_ context.Context, _ string, c contracts.CandidateRef, dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, "candidate.txt"), []byte(c.Commit), 0600)
}

type notesHarness struct {
	root  string
	calls int
}

func (h *notesHarness) Run(_ context.Context, r harness.Request) (string, error) {
	h.calls++
	if r.Repo != filepath.Join(h.root, "candidate") {
		return "", fmt.Errorf("candidate must have a separate checkout: %s", r.Repo)
	}
	notes := filepath.Join(h.root, "notes", "review.md")
	if !strings.Contains(r.Prompt, filepath.Dir(notes)) {
		return "", errors.New("persistent notes path missing from prompt")
	}
	if h.calls > 1 {
		if data, err := os.ReadFile(notes); err != nil || string(data) != "unfinished review" {
			return "", errors.New("review notes lost")
		}
	}
	if err := os.WriteFile(notes, []byte("unfinished review"), 0600); err != nil {
		return "", err
	}
	if h.calls == 1 {
		return "", errors.New("interrupted review")
	}
	return `{"summary":"reviewed","approved":true,"feedback":""}`, nil
}
func TestReviewPreservesNotesAcrossRetryAndCandidateReplacement(t *testing.T) {
	a, _, input := agentFixture(t)
	a.Persona.ResultContracts = []string{"review"}
	a.Candidates = replacingReader{}
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
	if err != nil {
		t.Fatal(err)
	}
	root := lease.Path()
	lease.Close()
	h := &notesHarness{root: root}
	a.Harness = h
	review := contracts.AgentReviewInput{Invocation: input.Invocation, AgentIdentity: input.AgentIdentity, AgentContext: input.AgentContext}
	review.ResultContract = "review"
	review.Candidate = &contracts.CandidateRef{Commit: "first"}
	if _, err := a.Review(context.Background(), review); err == nil || !strings.Contains(err.Error(), "interrupted review") {
		t.Fatalf("did not reach injected interruption: %v", err)
	}
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	review.Visit = 2
	review.Candidate.Commit = "second"
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	if h.calls != 3 {
		t.Fatal(h.calls)
	}
}
