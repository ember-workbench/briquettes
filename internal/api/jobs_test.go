package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/definition"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

type captureTemporal struct {
	client.Client
	executions   map[string]contracts.Execution
	options      client.StartWorkflowOptions
	workflowType string
}

func (c *captureTemporal) DescribeWorkflowExecution(context.Context, string, string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Type: &commonpb.WorkflowType{Name: c.workflowType}, Status: enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED}}, nil
}
func (c *captureTemporal) GetWorkflow(context.Context, string, string) client.WorkflowRun {
	return fixedRun{}
}

type fixedRun struct{ client.WorkflowRun }

func (fixedRun) Get(_ context.Context, out any) error {
	data, _ := json.Marshal(contracts.ExecutionResult{Outcome: "reported"})
	return json.Unmarshal(data, out)
}

func (c *captureTemporal) ExecuteWorkflow(_ context.Context, options client.StartWorkflowOptions, _ any, args ...any) (client.WorkflowRun, error) {
	c.options = options
	e := args[0].(contracts.Execution)
	if c.executions == nil {
		c.executions = map[string]contracts.Execution{}
	}
	if _, ok := c.executions[options.ID]; ok {
		return nil, &serviceerror.WorkflowExecutionAlreadyStarted{Message: "already started"}
	}
	c.executions[options.ID] = e
	return nil, nil
}

func configuredJobs(t *testing.T) (*TemporalJobs, *captureTemporal) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"workflows", "workers", "personas"} {
		os.Mkdir(filepath.Join(root, dir), 0700)
	}
	workflow, err := os.ReadFile("../../config/workflows/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "workflows", "software.yaml"), workflow, 0600)
	os.WriteFile(filepath.Join(root, "workflows", "triage.yaml"), []byte(`schema_version: 1
name: triage
start: investigate
outcomes: [reported]
inputs:
  issue_url: {type: url, required: true}
defaults: {on_limit: 'end:reported'}
steps:
  - id: investigate
    operation: agent.run
    worker: coder
    persona: coder
    with:
      result_contract: {value: report}
      instructions: {value: Investigate the supplied issue}
      task: {from: inputs.issue_url}
    routes: {completed: 'end:reported'}
`), 0600)
	workers := []contracts.WorkerDescriptor{
		{ID: "coder", Queue: "coder", Revision: "1", WorkspaceOwner: "coder", Personas: []string{"coder"}, Operations: []string{"git.checkout", "agent.run", "git.commit", "git.push"}},
		{ID: "reviewer", Queue: "reviewer", Revision: "1", WorkspaceOwner: "reviewer", Personas: []string{"reviewer"}, Operations: []string{"git.checkout", "agent.run"}},
		{ID: "github", Queue: "github", Revision: "1", Operations: []string{"github.ci.inspect", "github.pr.create"}},
	}
	for _, w := range workers {
		data, _ := json.Marshal(w)
		os.WriteFile(filepath.Join(root, "workers", w.ID+".yaml"), data, 0600)
	}
	for _, id := range []string{"coder", "reviewer"} {
		p := contracts.PersonaDescriptor{ID: id, Revision: "1", Instructions: id, ResultContracts: []string{"implementation", "review", "report"}}
		data, _ := json.Marshal(p)
		os.WriteFile(filepath.Join(root, "personas", id+".yaml"), data, 0600)
	}
	catalog, err := definition.Load(filepath.Join(root, "workflows"), filepath.Join(root, "workers"), filepath.Join(root, "personas"))
	if err != nil {
		t.Fatal(err)
	}
	temporal := &captureTemporal{}
	return &TemporalJobs{Client: temporal, Catalog: catalog, DefaultWorkflow: "software-change"}, temporal
}

func configuredInputs() map[string]string {
	return map[string]string{"task": "fix", "repository": "https://github.com/example/project.git", "base_branch": "main", "issue_url": "https://trollee.example/issues/123"}
}

func TestTransportInputParity(t *testing.T) {
	jobs, capture := configuredJobs(t)
	job := contracts.Job{ID: "http-job", Workflow: "software-change", Inputs: configuredInputs()}
	body, _ := json.Marshal(job)
	request := httptest.NewRequest(http.MethodPost, "/jobs", bytes.NewReader(body))
	response := httptest.NewRecorder()
	NewHandler(jobs, Config{}).ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatal(response.Code, response.Body.String())
	}
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "ignored because task input exists"})
	message.ID = "a2a-message"
	translated, err := jobFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"workflow": "software-change", "inputs": configuredInputs()}}})
	if err != nil {
		t.Fatal(err)
	}
	translated.ID = "http-job-2"
	if _, err := jobs.Submit(context.Background(), translated); err != nil {
		t.Fatal(err)
	}
	a, b := capture.executions["http-job"], capture.executions["http-job-2"]
	// Job-derived branch names differ; explicit workflow inputs must agree.
	delete(a.Inputs, "working_branch")
	delete(b.Inputs, "working_branch")
	if !reflect.DeepEqual(a.Inputs, b.Inputs) {
		t.Fatalf("HTTP %v A2A %v", a.Inputs, b.Inputs)
	}
	if capture.options.WorkflowIDReusePolicy != enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE || capture.options.RetryPolicy != nil {
		t.Fatal("changed execution retry/deduplication policy")
	}
}

func TestConfiguredDuplicatePreservesFirstSubmission(t *testing.T) {
	jobs, capture := configuredJobs(t)
	job := contracts.Job{ID: "job", Inputs: configuredInputs()}
	if _, err := jobs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	job.Inputs["task"] = "different"
	if _, err := jobs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if capture.executions["job"].Inputs["task"] != "fix" {
		t.Fatal("duplicate replaced original")
	}
}

func TestGenericWorkflowDoesNotManufactureTask(t *testing.T) {
	jobs, capture := configuredJobs(t)
	_, err := jobs.Submit(context.Background(), contracts.Job{ID: "triage-job", Workflow: "triage", MessageText: "human message", Inputs: map[string]string{"issue_url": "https://trollee.example/issues/123"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := capture.executions["triage-job"].Inputs["task"]; ok {
		t.Fatal("injected undeclared task")
	}
}

func TestConfiguredStatus(t *testing.T) {
	jobs, _ := configuredJobs(t)
	status, err := jobs.Status(context.Background(), "job")
	if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
		t.Fatal(status, err)
	}
}

func TestDurableArtifactDownload(t *testing.T) {
	jobs, _ := configuredJobs(t)
	store, _ := artifact.New(t.TempDir())
	ref, err := store.Put(context.Background(), "job", "text/plain", strings.NewReader("durable report"))
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(jobs, Config{Artifacts: store})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/jobs/job/artifacts/"+ref.ID, nil))
	if response.Code != 200 || response.Body.String() != "durable report" {
		t.Fatal(response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/jobs/other/artifacts/"+ref.ID, nil))
	if response.Code != 404 {
		t.Fatal("cross-job download", response.Code)
	}
}

func TestJobOuterDeadlineIsDeploymentOwned(t *testing.T) {
	jobs, capture := configuredJobs(t)
	jobs.ExecutionTimeout = 72 * time.Hour
	if _, err := jobs.Submit(context.Background(), contracts.Job{ID: "long", Inputs: configuredInputs()}); err != nil {
		t.Fatal(err)
	}
	if capture.options.WorkflowExecutionTimeout != 72*time.Hour {
		t.Fatal(capture.options.WorkflowExecutionTimeout)
	}
}

func TestA2AInputsWithoutText(t *testing.T) {
	message := a2a.NewMessage(a2a.MessageRoleUser)
	message.ID = "inputs-only"
	job, err := jobFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"workflow": "software-change", "inputs": configuredInputs()}}})
	if err != nil {
		t.Fatal(err)
	}
	if job.Inputs["task"] != "fix" {
		t.Fatal(job)
	}
}

func TestConfiguredSubmissionDoesNotInventDemoTask(t *testing.T) {
	catalog, err := definition.Load("../../config/workflows", "../../config/workers", "../../config/personas")
	if err != nil {
		t.Fatal(err)
	}
	jobs := &TemporalJobs{Catalog: catalog, DefaultWorkflow: "platform-triage"}
	if _, err := jobs.prepareSubmission(contracts.Job{ID: "missing-task"}); err == nil {
		t.Fatal("generic submission invented the old Slugify task")
	}
}

func TestHTTPRejectsRemovedPoCFields(t *testing.T) {
	for _, field := range []string{`"task":"fix"`, `"max_rounds":2`} {
		jobs, _ := configuredJobs(t)
		inputs, _ := json.Marshal(configuredInputs())
		body := fmt.Sprintf(`{"job_id":"job","inputs":%s,%s}`, inputs, field)
		response := httptest.NewRecorder()
		NewHandler(jobs, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/jobs", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("removed PoC field accepted: %s, %d", field, response.Code)
		}
	}
}
