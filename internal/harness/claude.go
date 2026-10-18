package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

const claudeCommand = "claude"

type claudeResult struct {
	IsError          bool            `json:"is_error"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

func (briquettes *Briquettes) runClaude(ctx context.Context, request Request, reviewing bool) (string, error) {
	tools := "Read,Glob,Grep"
	if !reviewing {
		tools += ",Write,Edit"
	}
	args := []string{
		"--print",
		"--output-format", "json",
		"--no-session-persistence",
		"--permission-mode", "dontAsk",
		"--tools", tools,
		"--allowedTools", tools,
	}
	schema := request.ResultSchema
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	if briquettes.config.Model != "" {
		args = append(args, "--model", briquettes.config.Model)
	}
	if err := briquettes.execute(ctx, request, claudeCommand, args); err != nil {
		return "", err
	}

	output, err := os.ReadFile(request.LogPath)
	if err != nil {
		return "", fmt.Errorf("read Claude response: %w", err)
	}
	return decodeClaudeResult(output, len(schema) > 0)
}

func decodeClaudeResult(output []byte, reviewing bool) (string, error) {
	// stdout and stderr share a log. Scan backward for the final JSON result,
	// tolerating diagnostic lines without interpreting them as model output.
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var result claudeResult
		if err := json.Unmarshal([]byte(lines[i]), &result); err != nil {
			continue
		}
		if result.IsError {
			return "", errors.New("Claude reported an execution error")
		}
		if reviewing && len(result.StructuredOutput) > 0 {
			return string(result.StructuredOutput), nil
		}
		if result.Result != "" {
			return result.Result, nil
		}
	}
	return "", errors.New("Claude did not return a usable JSON result")
}
