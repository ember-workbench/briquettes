package integration

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func smokeClient(t *testing.T, ctx context.Context) client.Client {
	t.Helper()
	if address := os.Getenv("TEMPORAL_SMOKE_ADDRESS"); address != "" {
		namespace := os.Getenv("TEMPORAL_NAMESPACE")
		if namespace == "" {
			namespace = "default"
		}
		c, err := client.DialContext(ctx, client.Options{HostPort: address, Namespace: namespace})
		require.NoError(t, err)
		t.Cleanup(c.Close)
		return c
	}
	path := os.Getenv("TEMPORAL_CLI")
	if path == "" {
		var err error
		path, err = exec.LookPath("temporal")
		require.NoError(t, err, "install Temporal CLI or supply TEMPORAL_SMOKE_ADDRESS")
	}
	s, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{ExistingPath: path, ClientOptions: &client.Options{Namespace: "default"}})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Stop()) })
	return s.Client()
}

// TestTemporalMessagingWorkerRestart is opt-in. It checks retained references and
// continuing expert messages after stopping and starting the actual SDK worker.
func TestTemporalMessagingWorkerRestart(t *testing.T) {
	if os.Getenv("RUN_TEMPORAL_SMOKE") != "1" {
		t.Skip("set RUN_TEMPORAL_SMOKE=1 with TEMPORAL_CLI or TEMPORAL_SMOKE_ADDRESS")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	tc := smokeClient(t, ctx)
	agent := &toolAgent{}
	remote, err := kagent.New(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	service := &coordination.Service{Client: tc, Config: testConfig(), Remote: remote}
	newWorker := func() worker.Worker {
		w := worker.New(tc, coordination.TaskQueue, worker.Options{})
		coordination.Register(w, remote, nil)
		require.NoError(t, w.Start())
		return w
	}
	w := newWorker()
	sessionID := uuid.NewString()
	who := workitems.Attribution{ActorID: "foreman", ActorName: "session-" + sessionID, SessionID: sessionID}
	id, err := service.CreateWorkItem(ctx, workitems.CreateRequest{Title: "Smoke", Description: "Worker restart", Repository: "demo"}, who)
	require.NoError(t, err)
	sent, err := service.SendExpertMessage(ctx, experts.Triage, experts.MessageRequest{Message: "First"}, who)
	require.NoError(t, err)
	agent.finishFor(t, "triage", sent.ResponseID, "First answer")
	before, err := service.GetWorkItem(ctx, id)
	require.NoError(t, err)
	w.Stop()
	w = newWorker()
	defer w.Stop()
	after, err := service.GetWorkItem(ctx, id)
	require.NoError(t, err)
	require.Equal(t, before.Experts, after.Experts)
	response, err := service.GetExpertResponse(ctx, experts.Triage, experts.ResponseRequest{ResponseID: sent.ResponseID}, who)
	require.NoError(t, err)
	require.Equal(t, "First answer", response.Response)
	followUp, err := service.SendExpertMessage(ctx, experts.Triage, experts.MessageRequest{Message: "Follow up"}, who)
	require.NoError(t, err)
	agent.finishFor(t, "triage", followUp.ResponseID, "Follow-up answer")
	agent.mu.Lock()
	require.Equal(t, before.Experts["triage"].SessionID, agent.requests[1].Message.ContextID)
	agent.mu.Unlock()
	_, err = service.CompleteWorkItem(ctx, workitems.CompleteRequest{Summary: "Restart verified"}, who)
	require.NoError(t, err)
}
