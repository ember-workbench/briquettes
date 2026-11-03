package briquettescli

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
	return newExecutionClientWithToken(baseURL, useA2A, os.Getenv(apiauth.EnvServiceToken))
}

func newExecutionClientWithToken(baseURL string, useA2A bool, token string) (*executionClient, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse API URL: %w", err)
	}
	if (parsed.Scheme != httpScheme && parsed.Scheme != httpsScheme) || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("API URL must be an absolute HTTP or HTTPS URL")
	}
	client := &executionClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: submissionHTTPTimeout, Transport: credentialTransport{origin: parsed, token: token}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if useA2A {
		a2aHTTP := *client.http
		a2aHTTP.Transport = boundedTransport{base: client.http.Transport, limit: responseBodyLimit}
		client.a2a = a2aclient.NewJSONRPCTransport(client.baseURL+wire.A2APath, &a2aHTTP)
	}
	client.rest, err = wire.NewClient(client.baseURL, wire.WithHTTPClient(client.http))
	if err != nil {
		return nil, fmt.Errorf("create API client: %w", err)
	}
	return client, nil
}

func (client *executionClient) start(ctx context.Context, request startRequest) (startAcceptance, error) {
	if client.a2a == nil {
		response, err := client.rest.SubmitExecution(ctx, toWireRequest(request))
		if err != nil {
			return startAcceptance{}, err
		}
		var submission wire.Submission
		if err := decodeRESTResponse(response, http.StatusAccepted, &submission); err != nil {
			return startAcceptance{}, err
		}
		return startAcceptance{ExecutionID: submission.ExecutionID, PlanID: submission.PlanID, StatusURL: submission.StatusURL}, nil
	}

	text := "Start execution for workflow " + request.Workflow
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: text})
	if request.ID != "" {
		message.ID = request.ID
	}
	blocking := false
	result, err := client.a2a.SendMessage(ctx, &a2a.MessageSendParams{
		Message: message,
		Config:  &a2a.MessageSendConfig{Blocking: &blocking},
		Metadata: map[string]any{"factory": struct {
			Repository string            `json:"repository"`
			Workflow   string            `json:"workflow"`
			Inputs     map[string]string `json:"inputs"`
		}{Repository: request.RepositoryID, Workflow: request.Workflow, Inputs: request.Inputs}},
	})
	if err != nil {
		return startAcceptance{}, err
	}
	task, ok := result.(*a2a.Task)
	if !ok {
		return startAcceptance{}, fmt.Errorf("expected an A2A task, got %T", result)
	}
	return startAcceptance{ExecutionID: string(task.ID), StatusURL: wire.ExecutionsPath + "/" + string(task.ID)}, nil
}

func (client *executionClient) status(ctx context.Context, id string) (wire.Execution, error) {
	var status wire.Execution
	if client.a2a == nil {
		response, err := client.rest.GetExecution(ctx, id)
		if err != nil {
			return status, err
		}
		var body wire.Execution
		if err := decodeRESTResponse(response, http.StatusOK, &body); err != nil {
			return status, err
		}
		return body, nil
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
