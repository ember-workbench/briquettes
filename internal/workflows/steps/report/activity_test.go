package report

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReportDoesNotRequireGit(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"triaged","report":"investigation details"}`
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext}

	result, err := a.Report(context.Background(), report)
	if err != nil || result.Report.ID == "" {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(fake.requests[0].Repo, ".git")); !os.IsNotExist(err) {
		t.Fatal("report required a repository")
	}
}

func TestReportVisitsHaveFreshDirectories(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"done","report":"details"}`
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext}

	_, err := a.Report(context.Background(), report)
	require.NoError(t, err)
	first := fake.requests[0].Repo
	require.NoError(t, os.WriteFile(filepath.Join(first, "prior"), []byte("old"), 0600))
	report.Visit++
	_, err = a.Report(context.Background(), report)
	require.NoError(t, err)
	require.NotEqual(t, first, fake.requests[1].Repo)
	_, err = os.Stat(filepath.Join(fake.requests[1].Repo, "prior"))
	require.True(t, os.IsNotExist(err))
}
