//go:build integration

package integration

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestMessagingWorkerRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	pool := poolWithRoster(t, testConfig())
	agent := &toolAgent{}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	service, workers := newService(t, pool, testConfig(), testAdapters(remote))
	require.NoError(t, workers.Start(ctx))
	stop := sync.OnceFunc(func() { require.NoError(t, workers.Stop(ctx)) })
	defer stop()
	created := createTestWorkItem(t, ctx, service, "Smoke", "Worker restart")
	id, sessionID := created.ID, created.Foreman.SessionID
	ctx = actors.WithActor(ctx, testAgent(sessionID, "foreman"))
	sent, err := service.Experts.SendExpertMessage(ctx, workitems.ID(id), delegations.MessageRequest{ExpertID: "spec", Message: "First"})
	require.NoError(t, err)
	agent.finishFor(t, ctx, "spec", string(sent), "First answer")
	before, err := service.GetWorkItem(ctx, workitems.ID(id))
	require.NoError(t, err)
	stop()
	service = startService(t, pool, testConfig(), remote)
	after, err := service.GetWorkItem(ctx, workitems.ID(id))
	require.NoError(t, err)
	require.Equal(t, before.Experts, after.Experts)
	response, err := service.Experts.GetExpertResponse(ctx, workitems.ID(id), delegations.ResponseRequest{DelegationID: sent})
	require.NoError(t, err)
	require.Equal(t, "First answer", response.Response)
	followUp, err := service.Experts.SendExpertMessage(ctx, workitems.ID(id), delegations.MessageRequest{ExpertID: "spec", Message: "Follow up"})
	require.NoError(t, err)
	agent.finishFor(t, ctx, "spec", string(followUp), "Follow-up answer")
	agent.mu.Lock()
	require.Equal(t, before.Experts["spec"].SessionID, agent.requests[1].Message.ContextID)
	agent.mu.Unlock()
	err = service.CompleteWorkItem(ctx, workitems.ID(id), workitems.CompleteRequest{Summary: "Restart verified"})
	require.NoError(t, err)
}
