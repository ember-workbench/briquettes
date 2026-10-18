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
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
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

func TestReviewDoesNotPrepareMissingCheckout(t *testing.T) {
	a, fake, input := agentFixture(t)
	a.Persona.ResultContracts = []string{"review"}
	a.Checkouts = &gitops.Activities{Workspaces: a.Workspaces, Artifacts: a.Artifacts}
	fake.response = `{"summary":"reviewed","approved":true}`
	review := contracts.AgentReviewInput{Invocation: input.Invocation, AgentIdentity: input.AgentIdentity, AgentContext: input.AgentContext}
	review.ResultContract = "review"
	review.Candidate = &contracts.CandidateRef{Commit: "candidate"}
	review.Checkout = &contracts.WorkspaceID{JobID: "job", PersonaID: "coder"}
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("review silently prepared its own checkout")
	}
	if len(fake.requests) != 0 {
		t.Fatal("review invoked an agent without code")
	}
}

func reviewFixture(t *testing.T) (*Activities, *fakeHarness, contracts.AgentReviewInput, *gitops.Activities, string) {
	t.Helper()
	a, fake, input, coder, root := implementationFixture(t)
	ctx := context.Background()
	committed, err := coder.Commit(ctx, contracts.CommitInput{Invocation: input.Invocation, CommitMessage: "candidate"})
	require.NoError(t, err)
	inv := input.Invocation
	inv.StepID = "push"
	_, err = coder.Push(ctx, contracts.PushInput{Invocation: inv, Candidate: committed.Candidate})
	require.NoError(t, err)
	manager, err := workspace.New(t.TempDir(), "reviewer")
	require.NoError(t, err)
	a.Workspaces = manager
	a.Persona = contracts.PersonaDescriptor{ID: "reviewer", Revision: "1", Instructions: "Review carefully", ResultContracts: []string{"review"}}
	reviewer := &gitops.Activities{Workspaces: manager, Artifacts: a.Artifacts, GitEnv: coder.GitEnv}
	a.Checkouts = reviewer
	inv.WorkerID = "reviewer"
	inv.StepID = "checkout-reviewer"
	checkout, err := reviewer.Checkout(ctx, contracts.CheckoutInput{Invocation: inv, Candidate: &committed.Candidate})
	require.NoError(t, err)
	review := contracts.AgentReviewInput{Invocation: inv, AgentIdentity: contracts.AgentIdentity{PersonaID: "reviewer", PersonaRevision: "1"}, AgentContext: contracts.AgentContext{PersonaInstructions: a.Persona.Instructions, ResultContract: "review", Task: "task", Instructions: "review", Checkout: &checkout.Workspace, Candidate: &committed.Candidate}}
	review.StepID = "review"
	return a, fake, review, reviewer, filepath.Join(root, "remote.git")
}

func TestReviewValidatesDecisionAndCandidateChecks(t *testing.T) {
	a, fake, review, _, _ := reviewFixture(t)
	review.Checks = &contracts.CICheckReport{Status: "passed", CandidateCommit: "other"}
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("mismatched CI accepted")
	}
	review.Checks.CandidateCommit = review.Candidate.Commit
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
	a, _, review, checkout, remote := reviewFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), *review.Checkout)
	require.NoError(t, err)
	root := lease.Path()
	lease.Close()
	h := &notesHarness{root: root}
	a.Harness = h
	require.NoError(t, os.Rename(remote, remote+"-offline"))
	if _, err := a.Review(context.Background(), review); err == nil || !strings.Contains(err.Error(), "interrupted review") {
		t.Fatalf("did not reach injected interruption: %v", err)
	}
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	require.NoError(t, os.Rename(remote+"-offline", remote))
	review.Visit = 2
	next := *review.Candidate
	next.Commit = gitCommand(t, remote, "commit-tree", next.Commit+"^{tree}", "-p", next.Commit, "-m", "next")
	gitCommand(t, remote, "update-ref", "refs/heads/"+next.WorkingBranch, next.Commit)
	review.Candidate = &next
	inv := review.Invocation
	inv.StepID = "checkout-reviewer"
	_, err = checkout.Checkout(context.Background(), contracts.CheckoutInput{Invocation: inv, Candidate: &next})
	require.NoError(t, err)
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	if h.calls != 3 {
		t.Fatal(h.calls)
	}
}

func TestReviewRejectsMissingOrWrongCheckout(t *testing.T) {
	for _, test := range []string{"deleted", "wrong_commit", "dirty", "wrong_job", "wrong_persona"} {
		t.Run(test, func(t *testing.T) {
			a, fake, review, _, _ := reviewFixture(t)
			lease, err := a.Workspaces.Acquire(context.Background(), *review.Checkout)
			require.NoError(t, err)
			path := filepath.Join(lease.Path(), "candidate")
			lease.Close()
			switch test {
			case "deleted":
				require.NoError(t, os.RemoveAll(path))
			case "wrong_commit":
				review.Candidate.Commit = strings.Repeat("a", 40)
			case "dirty":
				require.NoError(t, os.WriteFile(filepath.Join(path, "code.txt"), []byte("tampered"), 0600))
			case "wrong_job":
				review.Checkout.JobID = "other"
			case "wrong_persona":
				review.Checkout.PersonaID = "coder"
			}
			_, err = a.Review(context.Background(), review)
			require.Error(t, err)
			require.Empty(t, fake.requests, "agent must not run without its exact checkout")
			if test == "deleted" {
				_, err = os.Stat(path)
				require.True(t, os.IsNotExist(err), "review must not recreate checkout")
			}
		})
	}
}

func TestImplementationRejectsUnpreparedWorkspaceBeforeAgent(t *testing.T) {
	a, fake, input := agentFixture(t)
	git := &gitops.Activities{Workspaces: a.Workspaces, Artifacts: a.Artifacts}
	a.Checkouts, a.Committer = git, git
	input.Checkout = &contracts.WorkspaceID{JobID: input.JobID, PersonaID: input.PersonaID}
	_, err := a.Implement(context.Background(), input)
	require.ErrorContains(t, err, "git.checkout")
	require.Empty(t, fake.requests)
}
