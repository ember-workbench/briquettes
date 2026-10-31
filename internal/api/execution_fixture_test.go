package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"gopkg.in/yaml.v3"

	temporaladapter "github.com/ember-workbench/briquettes/internal/api/adapters/temporal"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type captureTemporal struct {
	client.Client
	executions   map[string]executionmodel.Snapshot
	options      client.StartWorkflowOptions
	workflowType string
	planIDs      map[string]string
}

func (c *captureTemporal) DescribeWorkflowExecution(_ context.Context, id string, _ string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	payload, _ := converter.GetDefaultDataConverter().ToPayload(c.planIDs[id])
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Memo: &commonpb.Memo{Fields: map[string]*commonpb.Payload{"plan_id": payload}}, Type: &commonpb.WorkflowType{Name: c.workflowType}, Status: enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED}}, nil
}
func (c *captureTemporal) GetWorkflow(context.Context, string, string) client.WorkflowRun {
	return fixedRun{}
}

type fixedRun struct{ client.WorkflowRun }

func (fixedRun) Get(_ context.Context, out any) error {
	data, _ := json.Marshal(executionmodel.Result{Outcome: "reported"})
	return json.Unmarshal(data, out)
}

func (c *captureTemporal) ExecuteWorkflow(_ context.Context, options client.StartWorkflowOptions, _ any, args ...any) (client.WorkflowRun, error) {
	c.options = options
	e := args[0].(executionmodel.Snapshot)
	if c.executions == nil {
		c.executions = map[string]executionmodel.Snapshot{}
	}
	if _, ok := c.executions[options.ID]; ok {
		return nil, &serviceerror.WorkflowExecutionAlreadyStarted{Message: "already started"}
	}
	c.executions[options.ID] = e
	if c.planIDs == nil {
		c.planIDs = map[string]string{}
	}
	c.planIDs[options.ID], _ = options.Memo["plan_id"].(string)
	return nil, nil
}

func configuredExecutions(t *testing.T) (*executionapp.Service, *captureTemporal) {
	t.Helper()
	root := t.TempDir()
	main, err := os.ReadFile("../../config/factory.yaml")
	require.NoError(t, err)
	// Preserve the provider/MCP catalogs when replacing repository fixtures.
	var factory map[string]any
	require.NoError(t, yaml.Unmarshal(main, &factory))
	factory["repositories"] = map[string]workflowcatalog.RepositoryConfig{
		"project": {URL: "https://github.com/example/project.git", BaseBranch: "main", Workflows: map[string]workflowcatalog.RepositoryWorkflow{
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
			file = "../../tests/fixtures/workflows/software-change/workflow.yaml"
		}
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		d, err := definition.Parse(data)
		require.NoError(t, err)
		for workspaceName := range d.Workspaces {
			d.Workspaces[workspaceName] = definition.Workspace{Worker: "development"}
		}
		for i := range d.Steps {
			if d.Steps[i].Workspace != "" {
				d.Steps[i].Worker = "development"
			}
		}
		if name == "custom-report" {
			d.Inputs = map[string]definition.InputDeclaration{"issue_url": {Type: "url", Required: true}, "repository": {Type: "repository_url"}, "base_branch": {Type: "git_branch"}}
			d.Steps[0].With["task_title"] = stepcontract.Binding{From: "inputs.issue_url"}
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
	catalog, err := workflowcatalog.Load(filepath.Join(root, "factory.yaml"), root, testRegistry(t))
	require.NoError(t, err)
	temporal := &captureTemporal{}
	return &executionapp.Service{Engine: temporaladapter.New(temporal, "namespace"), Catalog: catalog, Repository: &submissionMemory{}}, temporal
}
func configuredJob(id, name string, inputs map[string]string) executionapp.Request {
	if inputs == nil {
		inputs = map[string]string{}
	}
	if name == "software-change" {
		inputs["working_branch"] = "feature/task"
	}
	return executionapp.Request{RepositoryID: "project", ID: id, Workflow: name, Inputs: inputs}
}

func configuredInputs() map[string]string {
	return map[string]string{"working_branch": "feature/task", "task_title": "fix", "issue_url": "https://trollee.example/issues/123"}
}
