package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"google.golang.org/grpc"
)

const smokeTimeout = 45 * time.Second

// This is the only test that needs infrastructure. No implicit downloads or models.
func TestTemporalResearchLoop(t *testing.T) {
	if os.Getenv("RUN_TEMPORAL_SMOKE") != "1" {
		t.Skip("set RUN_TEMPORAL_SMOKE=1 with TEMPORAL_CLI or TEMPORAL_SMOKE_ADDRESS")
	}
	ctx, cancel := context.WithTimeout(t.Context(), smokeTimeout)
	defer cancel()
	tc := smokeClient(t, ctx)
	fake := &smokeAgent{ctx: ctx, tasks: map[a2a.TaskID]*a2a.Task{}, errors: make(chan error, 4)}
	grpcServer := grpc.NewServer()
	a2agrpc.NewHandler(fake).RegisterWith(grpcServer)
	card := a2asrv.NewStaticAgentCardHandler(&a2a.AgentCard{Name: "smoke", Version: "1", Description: "Summarize supplied text.", Skills: []a2a.AgentSkill{}, Capabilities: a2a.AgentCapabilities{PushNotifications: true}})
	gateway := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 {
			grpcServer.ServeHTTP(w, r)
			return
		}
		card.ServeHTTP(w, r)
	}))
	gateway.Config.Protocols = new(http.Protocols)
	gateway.Config.Protocols.SetHTTP1(true)
	gateway.Config.Protocols.SetUnencryptedHTTP2(true)
	gateway.Start()
	defer gateway.Close()
	defer grpcServer.Stop()
	remote, err := kagent.New(gateway.URL)
	require.NoError(t, err)
	defer remote.Close()
	w := worker.New(tc, coordination.TaskQueue, worker.Options{})
	coordination.Register(w, remote)
	require.NoError(t, w.Start())
	defer w.Stop()
	cfg := &config.Config{Repositories: map[string]config.RepositoryConfig{"demo": {URL: "https://github.com/example/demo.git"}}, Foreman: config.AgentRef{Namespace: "briquettes", Name: "foreman"}, Agents: map[string]config.AgentRef{"researcher": {Namespace: "briquettes", Name: "researcher"}}}
	service := &coordination.Service{Client: tc, Config: cfg}
	h, err := server.New(service)
	require.NoError(t, err)
	briquettes := httptest.NewServer(h)
	defer briquettes.Close()
	service.CallbackBaseURL = briquettes.URL
	defer func() { cancel(); fake.work.Wait() }()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, briquettes.URL+"/api/work-items", bytes.NewBufferString(`{"title":"Research","description":"Summarize supplied text.","repository":"demo"}`))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	response, err := briquettes.Client().Do(request)
	require.NoError(t, err)
	var accepted struct {
		WorkItemID string `json:"work_item_id"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&accepted))
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusAccepted, response.StatusCode)
	require.NotEmpty(t, accepted.WorkItemID)
	var final workitems.WorkItem
	err = tc.GetWorkflow(ctx, "briquettes-work-item-"+accepted.WorkItemID, "").Get(ctx, &final)
	select {
	case fakeErr := <-fake.errors:
		t.Fatalf("fake agent: %v; workflow: %v", fakeErr, err)
	default:
	}
	require.NoError(t, err)
	require.Equal(t, "completed", final.Status)
	require.Equal(t, "Research complete.", final.Summary)
	require.Len(t, final.Delegations, 1)
	require.Equal(t, "Supplied text summarized.", final.Delegations[0].Result.Summary)

	// Query after workflow closure must return the same application state.
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, briquettes.URL+"/api/work-items/"+accepted.WorkItemID, nil)
	require.NoError(t, err)
	response, err = briquettes.Client().Do(request)
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusOK, response.StatusCode)
	var queried workitems.WorkItem
	require.NoError(t, json.Unmarshal(body, &queried))
	require.Equal(t, final, queried)
	fake.work.Wait()
	select {
	case err := <-fake.errors:
		t.Fatalf("fake agent: %v", err)
	default:
	}
	require.NotContains(t, string(body), "provider-")
}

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

// Fake only the remote agents. Briquettes uses real HTTP, the official kagent
// client, activities, Temporal Signals, and the workflow throughout.
type smokeAgent struct {
	a2asrv.RequestHandler
	ctx    context.Context
	mu     sync.Mutex
	tasks  map[a2a.TaskID]*a2a.Task
	work   sync.WaitGroup
	errors chan error
}

func (s *smokeAgent) SendMessage(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	if r.Config == nil || !r.Config.ReturnImmediately || r.Config.PushConfig == nil {
		return nil, a2a.ErrInvalidParams
	}
	contextID := "provider-" + r.Tenant
	if r.Message.ContextID != "" && r.Message.ContextID != contextID {
		return nil, a2a.ErrInvalidParams
	}
	task := &a2a.Task{ID: a2a.TaskID("provider-" + r.Message.ID), ContextID: contextID, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}
	s.mu.Lock()
	s.tasks[task.ID] = task
	s.mu.Unlock()
	s.work.Add(1)
	go func() {
		defer s.work.Done()
		if err := s.perform(r, task); err != nil {
			s.errors <- err
		}
	}()
	return task, nil
}

func (s *smokeAgent) GetTask(_ context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[r.ID]
	if !ok {
		return nil, a2a.ErrTaskNotFound
	}
	return task, nil
}

func (s *smokeAgent) perform(r *a2a.SendMessageRequest, working *a2a.Task) error {
	completed := *working
	completed.Status.State = a2a.TaskStateCompleted
	var result map[string]any
	if r.Tenant == "briquettes/researcher" {
		result = map[string]any{"summary": "Supplied text summarized."}
	} else if r.Message.ContextID == "" {
		var initial struct {
			WorkItem workitems.WorkItem `json:"work_item"`
		}
		if err := json.Unmarshal([]byte(r.Message.Parts[0].Text()), &initial); err != nil {
			return err
		}
		result = map[string]any{"action": "delegate", "agent": "researcher", "instructions": initial.WorkItem.Description}
	} else {
		var updated workitems.WorkItem
		if err := json.Unmarshal([]byte(r.Message.Parts[0].Text()), &updated); err != nil {
			return err
		}
		if len(updated.Delegations) != 1 || updated.Delegations[0].Result == nil {
			return fmt.Errorf("foreman did not receive durable report")
		}
		result = map[string]any{"action": "complete", "summary": "Research complete."}
	}
	answer, err := json.Marshal(result)
	if err != nil {
		return err
	}
	part := a2a.NewTextPart(string(answer))
	completed.Artifacts = []*a2a.Artifact{{ID: "result", Parts: []*a2a.Part{part}}}

	s.mu.Lock()
	s.tasks[completed.ID] = &completed
	s.mu.Unlock()
	body, err := json.Marshal(a2a.StreamResponse{Event: &a2a.TaskStatusUpdateEvent{TaskID: completed.ID, ContextID: completed.ContextID, Status: completed.Status}})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(s.ctx, http.MethodPost, r.Config.PushConfig.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("callback status %d", response.StatusCode)
	}
	return nil
}
