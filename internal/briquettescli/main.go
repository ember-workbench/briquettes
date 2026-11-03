// Package briquettescli implements the Briquettes command-line client.
package briquettescli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/a2aproject/a2a-go/a2a"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	defaultAPIServiceURL  = "http://localhost:8000"
	executionWaitTimeout  = 3 * time.Hour
	executionPollInterval = 2 * time.Second
	responseBodyLimit     = 32 << 20
)

// Main runs the shared implementation used by briquettes and mr.
func Main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := runCLI(ctx, os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, safeText(err.Error()))
		code = 1
	}
	stop()
	os.Exit(code)
}

func runCLI(ctx context.Context, args []string, out, diagnostic io.Writer) (int, error) {
	if len(args) == 2 && args[0] == "help" && args[1] == "--man" {
		return 0, writeMan(out)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(out, rootHelp)
		return 0, err
	}
	if args[0] == "help" {
		if len(args) == 1 {
			_, err := io.WriteString(out, rootHelp)
			return 0, err
		}
		args = append(append([]string{}, args[1:]...), "--help")
	}
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		return 0, versionCommand(ctx, args[1:], out, diagnostic)
	}
	if (len(args) == 1 || len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) && isResource(args[0]) {
		return 0, writeResourceHelp(out, args[0])
	}

	if len(args) < 2 {
		return 0, fmt.Errorf("expected a resource and action; use mr --help")
	}
	command := args[0] + " " + args[1]
	description, ok := commandHelp[command]
	if !ok {
		return 0, fmt.Errorf("unknown command %q; use mr --help", command)
	}
	contractHelp, err := apiHelp(command)
	if err != nil {
		return 0, err
	}
	options, flags, err := commandFlags(command, diagnostic)
	if err != nil {
		return 0, err
	}
	flags.Usage = func() {}
	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, writeCommandHelp(out, command, description, contractHelp, flags)
		}
		return 0, fmt.Errorf("%w; use mr %s --help", err, command)
	}

	if flags.NArg() != 0 {
		return 0, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if err := options.validate(command); err != nil {
		return 0, err
	}
	if strings.HasPrefix(command, "profile ") {
		return 0, profileCommand(command, options, out)
	}
	if err := options.resolveConnection(); err != nil {
		return 0, err
	}
	client, err := newExecutionClientWithToken(options.url, options.a2a, options.token)
	if err != nil {
		return 0, err
	}
	switch command {
	case "repository list":
		return 0, printResponse(out, options.jsonOutput, http.StatusOK, func() (*http.Response, error) {
			params, err := apiParams[wire.ListRepositoriesParams](options.parameters)
			if err != nil {
				return nil, err
			}
			return client.rest.ListRepositories(ctx, params)
		})
	case "workflow list", "workflow get":
		workflows, err := client.workflows(ctx, options.repository)
		if err != nil {
			return 0, err
		}
		if command == "workflow list" {
			return 0, writeOutput(out, workflows, options.jsonOutput)
		}
		workflow, err := findWorkflow(workflows, options.workflow)
		if err != nil {
			return 0, err
		}
		return 0, writeOutput(out, workflow, options.jsonOutput)
	case "execution start":
		inputs, err := options.loadInputs(ctx)
		if err != nil {
			return 0, err
		}
		workflows, err := client.workflows(ctx, options.repository)
		if err != nil {
			return 0, err
		}
		workflow, err := findWorkflow(workflows, options.workflow)
		if err != nil {
			return 0, err
		}
		inputs, err = workflowInputs(workflow, inputs)
		if err != nil {
			return 0, err
		}
		acceptance, err := client.start(ctx, startRequest{RepositoryID: options.repository, Workflow: options.workflow, ID: options.id, Inputs: inputs})
		if err != nil {
			return 0, err
		}
		if err := writeOutput(out, acceptance, options.jsonOutput); err != nil {
			return 0, err
		}
		if options.wait {
			return waitForExecutionTo(ctx, client, acceptance.ExecutionID, options.timeout, out, diagnostic, options.jsonOutput)
		}
		return 0, nil
	case "execution list":
		return 0, printResponse(out, options.jsonOutput, http.StatusOK, func() (*http.Response, error) {
			params, err := apiParams[wire.ListExecutionsParams](options.parameters)
			if err != nil {
				return nil, err
			}
			return client.rest.ListExecutions(ctx, params)
		})
	case "execution get":
		status, err := client.status(ctx, options.id)
		if err != nil {
			return 0, err
		}
		return 0, writeOutput(out, status, options.jsonOutput)
	case "execution wait":
		return waitForExecutionTo(ctx, client, options.id, options.timeout, out, diagnostic, options.jsonOutput)
	case "execution detail":
		return 0, printResponse(out, options.jsonOutput, http.StatusOK, func() (*http.Response, error) { return client.rest.GetExecutionDetail(ctx, options.id) })
	case "execution cancel":
		if client.a2a != nil {
			_, err := client.a2a.CancelTask(ctx, &a2a.TaskIDParams{ID: a2a.TaskID(options.id)})
			if err != nil {
				return 0, err
			}
			return 0, writeOutput(out, wire.Cancellation{ExecutionID: options.id, CancelRequested: true}, options.jsonOutput)
		}
		return 0, printResponse(out, options.jsonOutput, http.StatusAccepted, func() (*http.Response, error) { return client.rest.CancelExecution(ctx, options.id) })
	case "execution events":
		return 0, printResponse(out, options.jsonOutput, http.StatusOK, func() (*http.Response, error) {
			params, err := apiParams[wire.GetExecutionEventsParams](options.parameters)
			if err != nil {
				return nil, err
			}
			return client.rest.GetExecutionEvents(ctx, options.id, params)
		})
	case "execution stream":
		params, err := apiParams[wire.StreamExecutionEventsParams](options.parameters)
		if err != nil {
			return 0, err
		}
		if options.rawOutput {
			return 0, client.stream(ctx, options.id, params, out)
		}
		return 0, client.streamOutput(ctx, options.id, params, out, options.jsonOutput)
	}
	return 0, fmt.Errorf("unsupported command %q", command)
}

func printResponse(out io.Writer, asJSON bool, expected int, request func() (*http.Response, error)) error {
	response, err := request()
	if err != nil {
		return err
	}
	var formatted json.RawMessage
	if err := decodeRESTResponse(response, expected, &formatted); err != nil {
		return err
	}
	return writeOutput(out, formatted, asJSON)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func waitForExecution(ctx context.Context, client *executionClient, id string) (int, error) {
	return waitForExecutionTo(ctx, client, id, executionWaitTimeout, os.Stdout, os.Stderr, false)
}

func waitForExecutionTo(ctx context.Context, client *executionClient, id string, timeout time.Duration, out, diagnostic io.Writer, asJSON bool) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	previous := ""
	ticker := time.NewTicker(executionPollInterval)
	defer ticker.Stop()
	for {
		status, err := client.status(ctx, id)
		if err != nil {
			return 0, fmt.Errorf("read execution %s; execution may still be active: %w", id, err)
		}
		progress := status.State
		if p := status.ExecutionProgress; p != nil {
			progress = fmt.Sprintf("%s step=%s worker=%s visit=%d stage=%s", status.State, p.Step, p.Worker, p.Visit, p.Stage)
		}
		if progress != previous {
			if _, err := fmt.Fprintln(diagnostic, safeText(progress)); err != nil {
				return 0, err
			}
			previous = progress
		}
		if terminalExecutionState(status.State) {
			if err := writeOutput(out, status, asJSON); err != nil {
				return 0, err
			}
			if status.State != executionmodel.StateCompleted {
				return 1, nil
			}
			return 0, nil
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("stopped waiting; execution %s may still be active: %w", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

func terminalExecutionState(state string) bool {
	switch state {
	case executionmodel.StateCompleted, executionmodel.StateFailed, executionmodel.StateCanceled, executionmodel.StateTimedOut, executionmodel.StateTerminated:
		return true
	}
	return false
}
