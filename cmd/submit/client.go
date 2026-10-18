package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2aclient"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

const submissionHTTPTimeout = 45 * time.Second

type jobClient struct {
	baseURL string
	http    *http.Client
	a2a     a2aclient.Transport
}

func newJobClient(baseURL string, useA2A bool) *jobClient {
	client := &jobClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: submissionHTTPTimeout},
	}
	if useA2A {
		client.a2a = a2aclient.NewJSONRPCTransport(client.baseURL+"/a2a", client.http)
	}
	return client
}

func (client *jobClient) submit(ctx context.Context, job contracts.Job) (contracts.Submission, error) {
	if client.a2a == nil {
		var submission contracts.Submission
		err := client.request(ctx, http.MethodPost, "/jobs", job, &submission)
		return submission, err
	}

	text := job.Inputs[contracts.FieldTask]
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
			BaseBranch string            `json:"base_branch"`
			Workflow   string            `json:"workflow,omitempty"`
			Inputs     map[string]string `json:"inputs,omitempty"`
		}{Repository: job.Repository, BaseBranch: job.BaseBranch, Workflow: job.Workflow, Inputs: job.Inputs}},
	})
	if err != nil {
		return contracts.Submission{}, err
	}
	task, ok := result.(*a2a.Task)
	if !ok {
		return contracts.Submission{}, fmt.Errorf("expected an A2A task, got %T", result)
	}
	return contracts.Submission{JobID: string(task.ID), StatusURL: "/jobs/" + string(task.ID)}, nil
}

func (client *jobClient) status(ctx context.Context, id string) (contracts.JobStatus, error) {
	var status contracts.JobStatus
	if client.a2a == nil {
		err := client.request(ctx, http.MethodGet, "/jobs/"+id, nil, &status)
		return status, err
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

func (client *jobClient) request(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, client.baseURL+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, data)
	}
	return json.NewDecoder(response.Body).Decode(output)
}
