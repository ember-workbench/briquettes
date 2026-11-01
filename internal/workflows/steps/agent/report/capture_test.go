package report

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
)

func TestAgentCaptureAcceptsDurableAnswerAndReceiptRecoveryCreatesNoSession(t *testing.T) {
	a, _, input := agentFixture(t)
	briquettes, err := harness.New(harness.Config{Backend: "mock", MockResponse: func(harness.Request) (string, error) {
		return `{"code":"completed","summary":"mock","report":"details"}`, nil
	}})
	require.NoError(t, err)
	a.Agent.Executor = &agent.Executor{Harness: briquettes}
	box, err := capture.OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	a.Agent.Capture = capture.NewFactory(box, events.Model{Backend: "mock", SelectionPolicy: "unknown"}, nil)
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext, Workspace: input.Workspace}

	first, err := a.Report(context.Background(), report)
	require.NoError(t, err)
	before, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	second, err := a.Report(context.Background(), report)
	require.NoError(t, err)
	require.Equal(t, first, second)
	after, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	require.Equal(t, before, after)
	starts, accepted := 0, 0
	for _, record := range after {
		if record.Format == "session.started" {
			starts++
		}
		if record.Format == "response.accepted" {
			var acceptance events.Acceptance
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &acceptance))
			require.True(t, acceptance.Accepted)
			accepted++
		}
	}
	require.Equal(t, 1, starts)
	require.Equal(t, 1, accepted)
}

func TestAgentDoesNotLaunchWhenInitialCaptureCannotPersist(t *testing.T) {
	a, fake, input := agentFixture(t)
	box, err := capture.OpenOutbox(t.TempDir(), 1)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	a.Agent.Capture = capture.NewFactory(box, events.Model{Backend: "mock", SelectionPolicy: "unknown"}, nil)
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext, Workspace: input.Workspace}

	_, err = a.Report(context.Background(), report)
	require.ErrorIs(t, err, capture.ErrCapacity)
	require.Empty(t, fake.requests)
}

func TestActivityPassesRuntimeToHarnessAndCapture(t *testing.T) {
	a, fake, input := agentFixture(t)
	box, err := capture.OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	a.Agent.Capture = capture.NewFactory(box, events.Model{Backend: "codex", RequestedModel: "process-default"}, nil)
	input.Runtime = &agentconfig.Runtime{Harness: "codex", Model: "frozen", ReasoningEffort: "high", Provider: agentconfig.Provider{URL: "https://gateway.example/v1", APIKeyEnv: "MODEL_KEY"}, MCPServers: map[string]agentconfig.MCPServer{"trollee": {URL: "https://gateway.example/mcp", Tools: []string{"ListIssues"}}}}
	report := Input{Invocation: input.Invocation, AgentContext: input.AgentContext, Workspace: input.Workspace}

	fake.response = `{"code":"completed","summary":"done","report":"findings"}`
	_, err = a.Report(context.Background(), report)
	require.NoError(t, err)
	require.Len(t, fake.requests, 1)
	require.Equal(t, input.Runtime, fake.requests[0].Runtime)
	records, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	starts, contexts := 0, 0
	for _, record := range records {
		switch record.Format {
		case "session.started":
			starts++
			var started events.SessionStart
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &started))
			require.Equal(t, "frozen", started.Model.RequestedModel)
			require.Equal(t, "high", started.Model.ReasoningEffort)
		case "session.context":
			contexts++
			var supplied struct {
				Context struct {
					Input AgentContext `json:"input"`
				} `json:"context"`
			}
			require.NoError(t, json.Unmarshal(*record.Body.Inline, &supplied))
			require.Equal(t, input.Runtime, supplied.Context.Input.Runtime)
		}
	}
	require.Equal(t, 1, starts)
	require.Equal(t, 1, contexts)
}
