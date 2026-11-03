package briquettescli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const inputFileSizeLimit = 1 << 20

type commandOptions struct {
	url, repository, workflow, id, inputsFile string
	profile, tokenEnv, token                  string
	a2a, wait                                 bool
	jsonOutput, rawOutput                     bool
	timeout                                   time.Duration
	inputs                                    inputValues
	parameters                                map[string]any
}

type inputValues map[string]string

func (v inputValues) String() string { return "" }
func (v inputValues) Set(argument string) error {
	name, value, ok := strings.Cut(argument, "=")
	if !ok || name == "" {
		return fmt.Errorf("expected --input name=value")
	}
	if _, exists := v[name]; exists {
		return fmt.Errorf("duplicate input %s", name)
	}
	v[name] = value
	return nil
}

func commandFlags(command string, diagnostic io.Writer) (*commandOptions, *flag.FlagSet, error) {
	o := &commandOptions{inputs: inputValues{}, parameters: map[string]any{}}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(diagnostic)
	if command != "version" {
		flags.BoolVar(&o.jsonOutput, "json", false, "Print JSON for automation; streaming emits one JSON frame per line")
	}
	if command == "execution stream" {
		flags.BoolVar(&o.rawOutput, "raw", false, "Print the unmodified SSE feed instead of readable output")
	}
	flags.StringVar(&o.url, "url", "", "API base URL; overrides API_SERVICE_URL and the selected profile")
	flags.StringVar(&o.profile, "profile", "", "Connection profile; overrides MR_PROFILE and the active profile")
	if command == "profile set" {
		flags.StringVar(&o.tokenEnv, "token-env", "", "Environment variable containing this profile's service token (default API_SERVICE_TOKEN)")
	}

	if err := bindAPIFlags(flags, command, o.parameters); err != nil {
		return nil, nil, err
	}
	switch command {
	case "workflow list", "workflow get", "execution start":
		flags.StringVar(&o.repository, "repository", "", "Configured repository ID")
	}
	switch command {
	case "workflow get", "execution start":
		flags.StringVar(&o.workflow, "workflow", "", "Workflow ID from workflow list")
	}
	switch command {
	case "execution start", "execution get", "execution wait", "execution cancel":
		flags.BoolVar(&o.a2a, "a2a", false, "Use A2A for this execution operation; discovery still uses REST")
	}
	if strings.HasPrefix(command, "execution ") && command != "execution list" {
		flags.StringVar(&o.id, "id", "", "Execution ID (optional deduplication ID when starting)")
	}
	if command == "execution start" {
		flags.Var(o.inputs, "input", "Workflow input name=value; repeat for multiple inputs")
		flags.StringVar(&o.inputsFile, "inputs-file", "", "JSON file containing a workflow input object; - reads stdin")
		flags.BoolVar(&o.wait, "wait", false, "Wait for the execution to finish after starting")
	}
	if command == "execution start" || command == "execution wait" {
		flags.DurationVar(&o.timeout, "timeout", executionWaitTimeout, "Maximum time to wait; stopping does not cancel the execution")
	}
	return o, flags, nil
}

func (o *commandOptions) validate(command string) error {
	if o.jsonOutput && o.rawOutput {
		return fmt.Errorf("--json and --raw cannot be combined")
	}
	switch command {
	case "workflow list", "workflow get", "execution start":
		if o.repository == "" {
			return fmt.Errorf("--repository is required")
		}
	}
	if (command == "workflow get" || command == "execution start") && o.workflow == "" {
		return fmt.Errorf("--workflow is required; use mr workflow list --repository ID")
	}
	if strings.HasPrefix(command, "execution ") && command != "execution start" && command != "execution list" && o.id == "" {
		return fmt.Errorf("--id is required")
	}
	if (command == "execution start" || command == "execution wait") && o.timeout <= 0 {
		return fmt.Errorf("--timeout must be positive")
	}
	return nil
}

func (o *commandOptions) loadInputs(ctx context.Context) (map[string]string, error) {
	inputs := map[string]string{}
	if o.inputsFile != "" {
		var file *os.File
		if o.inputsFile == "-" {
			opened, cleanup, err := inputStdin()
			if err != nil {
				return nil, err
			}
			defer cleanup()
			file = opened
		} else {
			opened, err := os.Open(o.inputsFile)
			if err != nil {
				return nil, fmt.Errorf("open inputs file: %w", err)
			}
			defer func() { _ = opened.Close() }()
			file = opened
		}
		data, err := readInput(ctx, file)
		if err != nil {
			return nil, fmt.Errorf("read inputs file: %w", err)
		}
		if len(data) > inputFileSizeLimit {
			return nil, fmt.Errorf("inputs file exceeds %d bytes", inputFileSizeLimit)
		}
		inputs, err = decodeInputs(data)
		if err != nil {
			return nil, err
		}
	}
	for key, value := range o.inputs {
		if _, ok := inputs[key]; ok {
			return nil, fmt.Errorf("duplicate input %s in file and --input", key)
		}
		inputs[key] = value
	}
	return inputs, nil
}
