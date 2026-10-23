package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/ember-workbench/briquettes/internal/repositoryworkflow"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

type captureTemporal struct {
	client.Client
	executions   map[string]definition.Execution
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
	return nil, nil
}

type fixtureLoader struct {
	definitions map[string]definition.Definition
	err         error
	calls       int
	request     definition.WorkflowSource
	commit      string
}

func (l *fixtureLoader) Load(_ context.Context, repository, baseBranch, name string) (repositoryworkflow.Loaded, error) {
	l.calls++
	l.request = definition.WorkflowSource{Repository: repository, BaseBranch: baseBranch}
	if l.err != nil {
		return repositoryworkflow.Loaded{}, l.err
	}
	d, ok := l.definitions[name]
	if !ok {
		return repositoryworkflow.Loaded{}, repositoryworkflow.ErrInvalidSource
	}
	commit := l.commit
	if commit == "" {
		commit = "abc123"
	}
	return repositoryworkflow.Loaded{Definition: d, Source: definition.WorkflowSource{Repository: repository, BaseBranch: baseBranch, Commit: commit, Path: ".midnight/workflows/" + name + "/workflow.yaml"}}, nil
}
func configuredJobs(t *testing.T) (*TemporalJobs, *captureTemporal) {
	t.Helper()
	workers, err := definition.LoadWorkers("../../config/workers")
	require.NoError(t, err)
	loader := &fixtureLoader{definitions: map[string]definition.Definition{}}
	for _, name := range []string{"software-change", "report-fixture"} {
		path := "../../tests/fixtures/slug-project/.midnight/workflows/" + name + "/workflow.yaml"
		if name == "report-fixture" {
			path = "../../tests/fixtures/workflows/report-fixture/workflow.yaml"
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		d, err := definition.Parse(data)
		require.NoError(t, err)
		loader.definitions[name] = d
	}
	report := loader.definitions["report-fixture"]
	report.Name = "custom-report"
	report.Inputs = map[string]definition.InputDeclaration{"issue_url": {Type: "url", Required: true}, "repository": {Type: "repository_url", Required: true}, "base_branch": {Type: "git_branch", Required: true}}
	report.Steps[0].With["task"] = operations.Binding{From: "inputs.issue_url"}
	loader.definitions["custom-report"] = report
	temporal := &captureTemporal{}
	return &TemporalJobs{Client: temporal, Loader: loader, Workers: workers}, temporal
}
func configuredJob(id, name string, inputs map[string]string) Request {
	if inputs == nil {
		inputs = map[string]string{}
	}
	inputs["repository"] = "https://github.com/example/project.git"
	inputs["base_branch"] = "main"
	if name == "software-change" {
		inputs["working_branch"] = "feature/task"
	}
	return Request{ID: id, Workflow: name, Inputs: inputs}
}

func configuredInputs() map[string]string {
	return map[string]string{"repository": "https://github.com/example/project.git", "base_branch": "main", "working_branch": "feature/task", "task": "fix", "issue_url": "https://trollee.example/issues/123"}
}

func TestTransportInputParity(t *testing.T) {
	jobs, capture := configuredJobs(t)
	job := configuredJob("http-job", "software-change", configuredInputs())
	body, _ := json.Marshal(job)
	request := httptest.NewRequest(http.MethodPost, "/api/jobs", bytes.NewReader(body))
	response := httptest.NewRecorder()
	authenticatedTestHandler(jobs, Config{}).ServeHTTP(response, request)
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
	jobs, capture := configuredJobs(t)
	job := configuredJob("job", "software-change", configuredInputs())
	if _, err := jobs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	first, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	loader := jobs.Loader.(*fixtureLoader)
	loader.commit = "def456"
	changed := loader.definitions["software-change"]
	changed.Steps[0].With["instructions"] = operations.Binding{Value: json.RawMessage(`"new branch guidance"`)}
	loader.definitions["software-change"] = changed
	coder := jobs.Workers["coder"]
	coder.Queue = "new-coder-queue"
	coder.Revision = "2"
	jobs.Workers["coder"] = coder
	job.Inputs["task"] = "different"
	if _, err := jobs.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	require.JSONEq(t, string(first), string(after), "duplicate changed the first accepted snapshot")
	require.Equal(t, "abc123", capture.executions["job"].Source.Commit)
	require.Equal(t, "factory-v1-coder", capture.executions["job"].Workers["coder"].Queue)
	if capture.executions["job"].Inputs["task"] != "fix" {
		t.Fatal("duplicate replaced original")
	}
}

func TestGenericWorkflowDoesNotManufactureTask(t *testing.T) {
	jobs, capture := configuredJobs(t)
	_, err := jobs.Submit(context.Background(), configuredJob("report-job", "custom-report", map[string]string{"issue_url": "https://trollee.example/issues/123"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := capture.executions["report-job"].Inputs["task"]; ok {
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
	handler := authenticatedTestHandler(jobs, Config{Artifacts: store})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/jobs/job/artifacts/"+ref.ID, nil))
	if response.Code != 200 || response.Body.String() != "durable report" {
		t.Fatal(response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/jobs/other/artifacts/"+ref.ID, nil))
	if response.Code != 404 {
		t.Fatal("cross-job download", response.Code)
	}
}

func TestJobOuterDeadlineIsDeploymentOwned(t *testing.T) {
	jobs, capture := configuredJobs(t)
	jobs.ExecutionTimeout = 72 * time.Hour
	if _, err := jobs.Submit(context.Background(), configuredJob("long", "software-change", configuredInputs())); err != nil {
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
	jobs, _ := configuredJobs(t)
	if _, err := jobs.prepareSubmission(context.Background(), configuredJob("missing-task", "report-fixture", nil)); err == nil {
		t.Fatal("invented task")
	}

}

func TestHTTPRejectsRemovedPoCFields(t *testing.T) {
	for _, field := range []string{`"task":"fix"`, `"max_rounds":2`, `"repository":"https://github.com/a/b.git"`, `"base_branch":"main"`, `"working_branch":"feature"`} {
		jobs, _ := configuredJobs(t)
		inputs, _ := json.Marshal(configuredInputs())
		body := fmt.Sprintf(`{"job_id":"job","inputs":%s,%s}`, inputs, field)
		response := httptest.NewRecorder()
		authenticatedTestHandler(jobs, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("removed PoC field accepted: %s, %d", field, response.Code)
		}
	}
}

func TestSubmissionLocatorsAndFailureClasses(t *testing.T) {
	jobs, capture := configuredJobs(t)
	loader := jobs.Loader.(*fixtureLoader)
	_, err := jobs.Submit(context.Background(), Request{ID: "invalid"})
	require.ErrorIs(t, err, ErrInvalidJob)
	require.Zero(t, loader.calls)
	loader.err = repositoryworkflow.ErrInvalidSource
	_, err = jobs.Submit(context.Background(), configuredJob("invalid", "software-change", configuredInputs()))
	require.ErrorIs(t, err, ErrInvalidJob)
	loader.err = errors.New("gateway unavailable")
	_, err = jobs.Submit(context.Background(), configuredJob("invalid", "software-change", configuredInputs()))
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrInvalidJob)
	require.Empty(t, capture.executions)
	loader.err = nil
	_, err = jobs.Submit(context.Background(), configuredJob("valid", "software-change", configuredInputs()))
	require.NoError(t, err)
	require.Equal(t, "main", loader.request.BaseBranch)
	require.Equal(t, "https://github.com/example/project.git", loader.request.Repository)
	require.Equal(t, "abc123", capture.executions["valid"].Source.Commit)
	require.Contains(t, capture.executions["valid"].Inputs, "repository")
}
func TestA2ATextDoesNotSupplyDeclaredTask(t *testing.T) {
	jobs, _ := configuredJobs(t)
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "must not become task"})
	message.ID = "missing-task"
	job, err := jobFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"workflow": "software-change", "inputs": map[string]string{}}}})
	require.NoError(t, err)
	_, err = jobs.Submit(context.Background(), job)
	require.ErrorIs(t, err, ErrInvalidJob)
}

func TestSoftwareWorkflowRequiresBranchInput(t *testing.T) {
	for _, branch := range []string{"feature/task", "", "--bad"} {
		jobs, _ := configuredJobs(t)
		inputs := configuredInputs()
		inputs["working_branch"] = branch
		data, _ := json.Marshal(Request{ID: "branch-test", Workflow: "software-change", Inputs: inputs})
		response := httptest.NewRecorder()
		authenticatedTestHandler(jobs, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/jobs", bytes.NewReader(data)))
		if branch == "feature/task" {
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		} else {
			require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		}
	}
}
