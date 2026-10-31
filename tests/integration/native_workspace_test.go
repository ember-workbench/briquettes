package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
)

const nativeTransferWorkflow = "NativeWorkspaceTransferProof"

type nativeTransferInput struct {
	Request      workspaceflow.Request
	Runtime      agentconfig.Runtime
	Prompt       string
	Expected     string
	Wait         bool
	SecondStep   bool
	StableOutput bool
}

func nativeTransfer(ctx workflow.Context, input nativeTransferInput) (workspaceflow.Result, error) {
	first, err := nativeTransferStep(ctx, input)
	if err != nil || !input.SecondStep {
		return first, err
	}
	input.Request.Setup.Source = &first.Saved
	input.Request.Setup.Invocation.Visit++
	input.Request.ActivityID = steps.ActivityID(input.Request.Setup.Invocation, "1")
	input.Expected, input.Prompt = input.Prompt, "second-state"
	return nativeTransferStep(ctx, input)
}

func nativeTransferStep(ctx workflow.Context, input nativeTransferInput) (workspaceflow.Result, error) {
	calls := 0
	return workspaceflow.ExecuteSession(ctx, input.Request, func(ctx workflow.Context, target workspaceflow.Target) (steps.Result, error) {
		calls++
		options := workflow.ActivityOptions{ActivityID: workspaceflow.BusinessActivityID(ctx, input.Request.ActivityID), TaskQueue: target.Queue, StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}, WaitForCancellation: true}
		if input.Wait {
			options.HeartbeatTimeout = 3 * time.Second
		}
		ctx = workflow.WithActivityOptions(ctx, options)
		inv := input.Request.Setup.Invocation
		call := managedworkspace.Input{Invocation: inv, Workspace: workspace.For(inv, "development", "working"), Runtime: &input.Runtime, Value: input.Prompt}
		call.Expected, call.Wait = input.Expected, input.Wait && calls == 1
		if input.Runtime.Harness == "" {
			call.Runtime = nil
		}
		var output managedworkspace.Output
		if err := workflow.ExecuteActivity(ctx, managedworkspace.ActivityName, call).Get(ctx, &output); err != nil {
			return steps.Result{}, err
		}
		if input.StableOutput {
			return steps.Result{Outcome: output.Outcome}, nil
		}
		host, _ := json.Marshal(output.Host)
		nativeID, _ := json.Marshal(output.NativeID)
		return steps.Result{Outcome: output.Outcome, Exports: map[string]json.RawMessage{"host": host, "native_id": nativeID}}, nil
	})
}

func TestPinnedNativeConversationResumesAfterSSHWorkspaceTransfer(t *testing.T) {
	for _, backend := range []string{"codex", "claude"} {
		t.Run(backend, func(t *testing.T) {
			fixture := newAffinityFixture(t, 2)
			nonce := fmt.Sprintf("retained-label-%d", time.Now().UnixNano())
			var mu sync.Mutex
			var continued bool
			var resumedHistory bool
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(io.LimitReader(r.Body, (4<<20)+1))
				if err != nil || len(body) > 4<<20 {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					return
				}
				mu.Lock()
				if continued && strings.Contains(string(body), nonce) {
					resumedHistory = true
				}
				mu.Unlock()
				if strings.Contains(r.URL.Path, "count_tokens") {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"input_tokens":1}`)
					return
				}
				if strings.Contains(r.URL.Path, "models") {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"data":[{"id":"fixture-model","type":"model"}]}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				emit := func(kind string, value any) {
					data, _ := json.Marshal(value)
					_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data)
				}
				if backend == "claude" {
					emit("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_fixture", "type": "message", "role": "assistant", "content": []any{}, "model": "fixture-model", "stop_reason": nil, "stop_sequence": nil, "usage": map[string]int{"input_tokens": 1, "output_tokens": 0}}})
					emit("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
					emit("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "Fixture response."}})
					emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
					emit("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 1}})
					emit("message_stop", map[string]any{"type": "message_stop"})
				} else {
					message := map[string]any{"id": "msg_fixture", "type": "message", "role": "assistant", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": "Fixture response.", "annotations": []any{}}}}
					emit("response.output_item.added", map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "msg_fixture", "type": "message", "role": "assistant", "content": []any{}}})
					emit("response.output_text.delta", map[string]any{"type": "response.output_text.delta", "item_id": "msg_fixture", "output_index": 0, "content_index": 0, "delta": "Fixture response."})
					emit("response.output_item.done", map[string]any{"type": "response.output_item.done", "output_index": 0, "item": message})
					emit("response.completed", map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp_fixture", "object": "response", "status": "completed", "model": "fixture-model", "output": []any{message}, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
				}
			})
			listener, err := net.Listen("tcp", "0.0.0.0:0")
			require.NoError(t, err)
			server := httptest.NewUnstartedServer(handler)
			server.Listener = listener
			server.Start()
			defer server.Close()
			// The provider stub is on the isolated controller's Docker network, not a host port.
			addresses, err := net.InterfaceAddrs()
			require.NoError(t, err)
			var address string
			for _, candidate := range addresses {
				if ip, ok := candidate.(*net.IPNet); ok && ip.IP.To4() != nil && !ip.IP.IsLoopback() {
					address = ip.IP.String()
					break
				}
			}
			require.NotEmpty(t, address)
			provider := "http://" + net.JoinHostPort(address, fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)) + "/v1"
			id := fixture.workflowQueue + "-native"
			input := nativeTransferInput{Prompt: "Remember this label for our conversation: " + nonce, Runtime: agentconfig.Runtime{Harness: backend, Model: "fixture-model", Provider: agentconfig.Provider{URL: provider, APIKeyEnv: managedworkspace.EnvModelKey}}, Request: workspaceflow.Request{Setup: workspaceflow.SetupInput{Invocation: workspaceInvocation("native", 1), Group: "development", Names: []string{"working"}}, WorkerQueue: managedworkspace.SharedQueue, SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: 2 * time.Minute}, ManagerOptions: workflow.ActivityOptions{TaskQueue: fixture.managerQueue, StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Minute}}}
			input.Request.Setup.Invocation.ExecutionID = id
			execute := func(suffix string) workspaceflow.Result {
				input.Request.ActivityID = steps.ActivityID(input.Request.Setup.Invocation, "1")
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				run, err := fixture.connection.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id + suffix, TaskQueue: fixture.workflowQueue, WorkflowExecutionTimeout: 2 * time.Minute}, nativeTransferWorkflow, input)
				require.NoError(t, err)
				var result workspaceflow.Result
				require.NoError(t, run.Get(ctx, &result))
				return result
			}
			first := execute("-first")
			var firstID, firstHost string
			require.NoError(t, json.Unmarshal(first.Output.Exports["native_id"], &firstID))
			require.NoError(t, json.Unmarshal(first.Output.Exports["host"], &firstHost))
			require.NotEmpty(t, firstID)
			service := fixture.replicas[firstHost]
			compose(t, "stop", service)
			t.Cleanup(func() { compose(t, "start", service) })
			input.Request.Setup.Source = &first.Saved
			input.Request.Setup.Invocation.Visit++
			input.Prompt = "Continue our conversation."
			mu.Lock()
			continued = true
			mu.Unlock()
			second := execute("-second")
			var secondID, secondHost string
			require.NoError(t, json.Unmarshal(second.Output.Exports["native_id"], &secondID))
			require.NoError(t, json.Unmarshal(second.Output.Exports["host"], &secondHost))
			require.Equal(t, firstID, secondID)
			require.NotEqual(t, firstHost, secondHost)
			mu.Lock()
			observed := resumedHistory
			mu.Unlock()
			require.True(t, observed, "the resumed CLI must send history from the first worker to the provider")
		})
	}
}
