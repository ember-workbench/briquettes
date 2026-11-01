package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2aclient"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	submissionHTTPTimeout = 45 * time.Second
	responseErrorLimit    = 4096
	httpScheme            = "http"
	httpsScheme           = "https"
)

type executionClient struct {
	baseURL string
	http    *http.Client
	a2a     a2aclient.Transport
	rest    *wire.Client
}

func newExecutionClient(baseURL string, useA2A bool) (*executionClient, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse factory URL: %w", err)
	}
	if (parsed.Scheme != httpScheme && parsed.Scheme != httpsScheme) || parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("factory URL must be an absolute HTTP or HTTPS URL")
	}
	client := &executionClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: submissionHTTPTimeout, Transport: credentialTransport{origin: parsed, token: os.Getenv(apiauth.EnvServiceToken)}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if useA2A {
		client.a2a = a2aclient.NewJSONRPCTransport(client.baseURL+wire.A2APath, client.http)
	} else {
		client.rest, err = wire.NewClient(client.baseURL, wire.WithHTTPClient(client.http))
		if err != nil {
			return nil, fmt.Errorf("create factory client: %w", err)
		}
	}
	return client, nil
}

func (client *executionClient) submit(ctx context.Context, job submitRequest) (submitAcceptance, error) {
	if client.a2a == nil {
		response, err := client.rest.SubmitExecution(ctx, toWireRequest(job))
		if err != nil {
			return submitAcceptance{}, err
		}
		defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
		if err := checkRESTResponse(response, http.StatusAccepted); err != nil {
			return submitAcceptance{}, err
		}
		var submission wire.Submission
		if err := json.NewDecoder(response.Body).Decode(&submission); err != nil {
			return submitAcceptance{}, err
		}
		return submitAcceptance{ExecutionID: submission.ExecutionID, PlanID: submission.PlanID, StatusURL: submission.StatusURL}, nil
	}

	text := job.Inputs[inputTaskTitle]
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: text})
	if job.ID != "" {
		message.ID = job.ID
	}
	blocking := false
	result, err := client.a2a.SendMessage(ctx, &a2a.MessageSendParams{
		Message: message,
		Config:  &a2a.MessageSendConfig{Blocking: &blocking},
		Metadata: map[string]any{"factory": struct {
			Repository string            `json:"repository"`
			Workflow   string            `json:"workflow"`
			Inputs     map[string]string `json:"inputs"`
		}{Repository: job.RepositoryID, Workflow: job.Workflow, Inputs: job.Inputs}},
	})
	if err != nil {
		return submitAcceptance{}, err
	}
	task, ok := result.(*a2a.Task)
	if !ok {
		return submitAcceptance{}, fmt.Errorf("expected an A2A task, got %T", result)
	}
	return submitAcceptance{ExecutionID: string(task.ID), StatusURL: wire.ExecutionsPath + "/" + string(task.ID)}, nil
}

func (client *executionClient) status(ctx context.Context, id string) (executionmodel.Execution, error) {
	var status executionmodel.Execution
	if client.a2a == nil {
		response, err := client.rest.GetExecution(ctx, id)
		if err != nil {
			return status, err
		}
		defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
		if err := checkRESTResponse(response, http.StatusOK); err != nil {
			return status, err
		}
		var body wire.Execution
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			return status, err
		}
		return fromWireStatus(body), nil
	}

	task, err := client.a2a.GetTask(ctx, &a2a.TaskQueryParams{ID: a2a.TaskID(id)})
	if err != nil {
		return status, err
	}
	// A2A metadata is an extensible object. Decode our one namespaced extension
	// once at the boundary; the rest of the CLI works with typed factory values.
	extension, ok := task.Metadata["factory"]
	if !ok {
		return status, fmt.Errorf("A2A task is missing factory status metadata")
	}
	data, err := json.Marshal(extension)
	if err != nil {
		return status, err
	}
	err = json.Unmarshal(data, &status)
	return status, err
}

func checkRESTResponse(response *http.Response, expected int) error {
	if response.StatusCode == expected {
		return nil
	}
	if response.StatusCode >= 300 {
		data, err := io.ReadAll(io.LimitReader(response.Body, responseErrorLimit))
		if err != nil {
			return fmt.Errorf("read HTTP %d response: %w", response.StatusCode, err)
		}
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, data)
	}
	return fmt.Errorf("unexpected HTTP status %d", response.StatusCode)
}
