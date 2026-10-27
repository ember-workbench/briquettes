package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"gopkg.in/yaml.v3"
	"path/filepath"
)

type captureTemporal struct {
	client.Client
	executions   map[string]definition.Execution
	options      client.StartWorkflowOptions
	workflowType string
	planIDs      map[string]string
}

func (c *captureTemporal) DescribeWorkflowExecution(_ context.Context, id string, _ string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	payload, _ := converter.GetDefaultDataConverter().ToPayload(c.planIDs[id])
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Memo: &commonpb.Memo{Fields: map[string]*commonpb.Payload{runPlanMemoKey: payload}}, Type: &commonpb.WorkflowType{Name: c.workflowType}, Status: enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED}}, nil
}
func (c *captureTemporal) GetWorkflow(context.Context, string, string) client.WorkflowRun {
	return fixedRun{}
}

type fixedRun struct{ client.WorkflowRun }

func (fixedRun) Get(_ context.Context, out any) error {
	data, _ := json.Marshal(execution.Result{Outcome: "reported"})
	return json.Unmarshal(data, out)
}

func (c *captureTemporal) ExecuteWorkflow(_ context.Context, options client.StartWorkflowOptions, _ any, args ...any) (client.WorkflowRun, error) {
	c.options = options
	e := args[0].(definition.Execution)
	if c.executions == nil {
		c.executions = map[string]definition.Execution{}
	}
	if _, ok := c.executions[options.ID]; ok {
		return nil, &serviceerror.WorkflowExecutionAlreadyStarted{Message: "already started"}
	}
	c.executions[options.ID] = e
	if c.planIDs == nil {
		c.planIDs = map[string]string{}
	}
	c.planIDs[options.ID], _ = options.Memo[runPlanMemoKey].(string)
	return nil, nil
}

func configuredRuns(t *testing.T) (*RunService, *captureTemporal) {
	t.Helper()
	root := t.TempDir()
	main, err := os.ReadFile("../../config/factory.yaml")
	require.NoError(t, err)
	// Preserve the provider/MCP catalogs when replacing repository fixtures.
	var factory map[string]any
	require.NoError(t, yaml.Unmarshal(main, &factory))
	factory["repositories"] = map[string]definition.RepositoryConfig{
		"project": {URL: "https://github.com/example/project.git", BaseBranch: "main", Workflows: map[string]definition.RepositoryWorkflow{
			"software-change": {Template: "software-change"},
			"report-fixture":  {Template: "report-fixture"},
			"custom-report":   {Template: "custom-report"},
		}},
	}
	config, err := json.Marshal(factory)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "factory.yaml"), config, 0600))
	for _, name := range []string{"software-change", "report-fixture", "custom-report"} {
		file := "../../tests/fixtures/workflows/report-fixture/workflow.yaml"
		if name == "software-change" {
			file = "../../tests/fixtures/slug-project/.midnight/workflows/software-change/workflow.yaml"
		}
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		d, err := definition.Parse(data)
		require.NoError(t, err)
		if name == "custom-report" {
			d.Inputs = map[string]definition.InputDeclaration{"issue_url": {Type: "url", Required: true}, "repository": {Type: "repository_url"}, "base_branch": {Type: "git_branch"}}
			d.Steps[0].With["task_title"] = operations.Binding{From: "inputs.issue_url"}
		}
		for i := range d.Steps {
			if _, ok := d.Steps[i].With["instruction_files"]; ok {
				delete(d.Steps[i].With, "instruction_files")
				d.Steps[i].With["instructions"] = operations.Binding{Value: json.RawMessage(`"Test guidance."`)}
			}
		}
		data, err = json.Marshal(d)
		require.NoError(t, err)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &fields))
		delete(fields, "name")
		data, err = json.Marshal(fields)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, name+".yaml"), data, 0600))
	}
	catalog, err := definition.LoadCatalog(filepath.Join(root, "factory.yaml"), root)
	require.NoError(t, err)
	temporal := &captureTemporal{}
	return &RunService{Client: temporal, Catalog: catalog, Repository: &submissionMemory{}}, temporal
}
func configuredJob(id, name string, inputs map[string]string) Request {
	if inputs == nil {
		inputs = map[string]string{}
	}
	if name == "software-change" {
		inputs["working_branch"] = "feature/task"
	}
	return Request{RepositoryID: "project", ID: id, Workflow: name, Inputs: inputs}
}

func configuredInputs() map[string]string {
	return map[string]string{"working_branch": "feature/task", "task_title": "fix", "issue_url": "https://trollee.example/issues/123"}
}

func TestTransportInputParity(t *testing.T) {
	runs, capture := configuredRuns(t)
	job := configuredJob("http-job", "software-change", configuredInputs())
	body, _ := json.Marshal(job)
	request := httptest.NewRequest(http.MethodPost, "/api/runs", bytes.NewReader(body))
	response := httptest.NewRecorder()
	authenticatedTestHandler(runs, Config{}).ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatal(response.Code, response.Body.String())
	}
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "ignored because task input exists"})
	message.ID = "a2a-message"
	translated, err := runFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": configuredInputs()}}})
	if err != nil {
		t.Fatal(err)
	}
	translated.ID = "http-job-2"
	if _, err := runs.Submit(context.Background(), translated); err != nil {
		t.Fatal(err)
	}
	a, b := capture.executions["http-job"], capture.executions["http-job-2"]
	require.Equal(t, "feature/task", a.Inputs["working_branch"])
	require.Equal(t, a.Request, b.Request)
	if !reflect.DeepEqual(a.Inputs, b.Inputs) {
		t.Fatalf("HTTP %v A2A %v", a.Inputs, b.Inputs)
	}
	if capture.options.WorkflowIDReusePolicy != enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE || capture.options.RetryPolicy != nil {
		t.Fatal("changed execution retry/deduplication policy")
	}
}

func TestConfiguredDuplicatePreservesFirstSubmission(t *testing.T) {
	runs, capture := configuredRuns(t)
	job := configuredJob("job", "software-change", configuredInputs())
	if _, err := runs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	first, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	job.Inputs["task_title"] = "different"
	if _, err := runs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	require.JSONEq(t, string(first), string(after), "duplicate changed the first accepted snapshot")
	require.Equal(t, "configuration", capture.executions["job"].Source.Kind)
	require.Equal(t, "factory-v1-coder", capture.executions["job"].Workers["coder"].Queue)
	if capture.executions["job"].Inputs["task_title"] != "fix" {
		t.Fatal("duplicate replaced original")
	}
}

func TestGenericWorkflowDoesNotManufactureTask(t *testing.T) {
	runs, capture := configuredRuns(t)
	_, err := runs.Submit(context.Background(), configuredJob("report-job", "custom-report", map[string]string{"issue_url": "https://trollee.example/issues/123"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := capture.executions["report-job"].Inputs["task_title"]; ok {
		t.Fatal("injected undeclared task")
	}
}

func TestConfiguredStatus(t *testing.T) {
	runs, _ := configuredRuns(t)
	status, err := runs.Status(context.Background(), "job")
	if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
		t.Fatal(status, err)
	}
}

func TestDurableArtifactDownload(t *testing.T) {
	runs, _ := configuredRuns(t)
	store, _ := artifact.New(t.TempDir())
	ref, err := store.Put(context.Background(), "job", "text/plain", strings.NewReader("durable report"))
	if err != nil {
		t.Fatal(err)
	}
	handler := authenticatedTestHandler(runs, Config{Artifacts: store})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/runs/job/artifacts/"+ref.ID, nil))
	if response.Code != 200 || response.Body.String() != "durable report" {
		t.Fatal(response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/runs/other/artifacts/"+ref.ID, nil))
	if response.Code != 404 {
		t.Fatal("cross-job download", response.Code)
	}
}

func TestJobOuterDeadlineIsDeploymentOwned(t *testing.T) {
	runs, capture := configuredRuns(t)
	runs.ExecutionTimeout = 72 * time.Hour
	if _, err := runs.Submit(context.Background(), configuredJob("long", "software-change", configuredInputs())); err != nil {
		t.Fatal(err)
	}
	if capture.options.WorkflowExecutionTimeout != 72*time.Hour {
		t.Fatal(capture.options.WorkflowExecutionTimeout)
	}
}

func TestA2AInputsWithoutText(t *testing.T) {
	message := a2a.NewMessage(a2a.MessageRoleUser)
	message.ID = "inputs-only"
	job, err := runFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": configuredInputs()}}})
	if err != nil {
		t.Fatal(err)
	}
	if job.Inputs["task_title"] != "fix" {
		t.Fatal(job)
	}
}

func TestConfiguredSubmissionDoesNotInventDemoTask(t *testing.T) {
	runs, _ := configuredRuns(t)
	if _, err := runs.prepareSubmission(context.Background(), configuredJob("missing-task", "report-fixture", nil)); err == nil {
		t.Fatal("invented task")
	}

}

func TestHTTPRejectsRemovedPoCFields(t *testing.T) {
	for _, field := range []string{`"task_title":"fix"`, `"max_rounds":2`, `"repository":"https://github.com/a/b.git"`, `"base_branch":"main"`, `"working_branch":"feature"`} {
		runs, _ := configuredRuns(t)
		inputs, _ := json.Marshal(configuredInputs())
		body := fmt.Sprintf(`{"run_id":"job","inputs":%s,%s}`, inputs, field)
		response := httptest.NewRecorder()
		authenticatedTestHandler(runs, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/runs", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("removed PoC field accepted: %s, %d", field, response.Code)
		}
	}
}

func TestSubmissionRejectsUnknownRepositoryOrWorkflow(t *testing.T) {
	runs, capture := configuredRuns(t)
	for _, job := range []Request{
		{ID: "invalid"},
		{ID: "invalid", RepositoryID: "missing", Workflow: "software-change", Inputs: configuredInputs()},
		{ID: "invalid", RepositoryID: "project", Workflow: "missing", Inputs: configuredInputs()},
	} {
		_, err := runs.Submit(context.Background(), job)
		require.ErrorIs(t, err, ErrInvalidRun)
	}
	require.Empty(t, capture.executions)
}
func TestA2ATextDoesNotSupplyDeclaredTask(t *testing.T) {
	runs, _ := configuredRuns(t)
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "must not become task"})
	message.ID = "missing-task"
	job, err := runFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": map[string]string{}}}})
	require.NoError(t, err)
	_, err = runs.Submit(context.Background(), job)
	require.ErrorIs(t, err, ErrInvalidRun)
}

func TestSoftwareWorkflowRequiresBranchInput(t *testing.T) {
	for _, branch := range []string{"feature/task", "", "--bad"} {
		runs, _ := configuredRuns(t)
		inputs := configuredInputs()
		inputs["working_branch"] = branch
		data, _ := json.Marshal(Request{RepositoryID: "project", ID: "branch-test", Workflow: "software-change", Inputs: inputs})
		response := httptest.NewRecorder()
		authenticatedTestHandler(runs, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/runs", bytes.NewReader(data)))
		if branch == "feature/task" {
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		} else {
			require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		}
	}
}
