// submit starts a factory job and optionally polls it to completion.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	factoryapi "github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	"github.com/ember-workbench/briquettes/internal/operations"
)

const defaultAPIServiceURL = "http://localhost:8000"

func main() {
	exitCode, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(exitCode)
}

func run() (int, error) {
	baseURL := os.Getenv(factoryclient.EnvServiceURL)
	if baseURL == "" {
		baseURL = defaultAPIServiceURL
	}
	url := flag.String("url", baseURL, "Factory API URL")
	useA2A := flag.Bool("a2a", false, "Use the official A2A client for submission and polling")
	wait := flag.Bool("wait", false, "Wait for completion")
	workflowName := flag.String(operations.FieldWorkflow, "", "Configured repository workflow ID")
	repository := flag.String(operations.FieldRepository, "", "Configured repository ID")
	workingBranch := flag.String("branch", "", "Workflow working branch input")
	issueURL := flag.String("issue-url", "", "Trollee issue URL")
	id := flag.String("id", "", "Stable HTTP job ID or A2A message ID for deduplication")
	title := flag.String("title", "", "Task title")
	description := flag.String("description", "", "Optional task description")
	flag.Parse()
	if flag.NArg() != 0 {
		return 0, fmt.Errorf("use --title and optional --description instead of positional task text")
	}

	if *repository == "" || *workflowName == "" {
		return 0, fmt.Errorf("--repository and --workflow are required")
	}
	runs, err := newRunClient(*url, *useA2A)
	if err != nil {
		return 0, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Hour)
	defer cancel()

	inputs := taskInputs(*title, *description, *workingBranch, *issueURL)
	submission, err := runs.submit(ctx, factoryapi.Request{RepositoryID: *repository, ID: *id, Workflow: *workflowName, Inputs: inputs})
	if err != nil {
		return 0, err
	}
	if err := printJSON(submission); err != nil {
		return 0, err
	}
	if !*wait {
		return 0, nil
	}
	return waitForRun(ctx, runs, submission.RunID)
}

func waitForRun(ctx context.Context, runs *runClient, id string) (int, error) {
	previous := ""
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		status, err := runs.status(ctx, id)
		if err != nil {
			return 0, err
		}
		progress := status.State
		if p := status.ExecutionProgress; p != nil {
			progress = fmt.Sprintf("%s step=%s worker=%s visit=%d stage=%s", status.State, p.Step, p.Worker, p.Visit, p.Stage)
		}
		if progress != previous {
			fmt.Fprintln(os.Stderr, progress)
			previous = progress
		}

		if terminalRunState(status.State) {
			if err := printJSON(status); err != nil {
				return 0, err
			}
			if status.State != factoryapi.RunStateCompleted {
				return 1, nil
			}
			if status.ExecutionResult != nil && status.ExecutionResult.Outcome == agent.OutcomeChangesRequested {
				return 2, nil
			}
			return 0, nil
		}

		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("stopped waiting; run %s may still be executing: %w", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func taskInputs(title, description, branch, issueURL string) map[string]string {
	inputs := map[string]string{}
	for key, value := range map[string]string{operations.FieldTaskTitle: title, operations.FieldTaskDescription: description, operations.FieldIssueURL: issueURL, operations.FieldWorkingBranch: branch} {
		if value != "" {
			inputs[key] = value
		}
	}
	return inputs
}

func terminalRunState(state string) bool {
	switch state {
	case factoryapi.RunStateCompleted, factoryapi.RunStateFailed, factoryapi.RunStateCanceled, factoryapi.RunStateTimedOut, factoryapi.RunStateTerminated:
		return true
	}
	return false
}
