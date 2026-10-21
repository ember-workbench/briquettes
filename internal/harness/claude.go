package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	// Only Claude's structured response is retained, with a fixed bound. stderr
	// goes directly to its log stream and cannot contaminate the response.
	response := &claudeResponse{}
	request.Stdout = io.MultiWriter(request.stdoutOrDiscard(), response)
	if err := briquettes.execute(ctx, request, claudeCommand, args); err != nil {
		return "", err
	}
	if response.overflow {
		return "", fmt.Errorf("Claude response exceeds size limit")
	}
	output := response.Bytes()
	return decodeClaudeResult(output, len(schema) > 0)
}

func decodeClaudeResult(output []byte, reviewing bool) (string, error) {
	// Scan backward through stdout for the final JSON result,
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

const claudeResponseLimit = 16 << 20

type claudeResponse struct {
	bytes.Buffer
	overflow bool
}

func (b *claudeResponse) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len()+n > claudeResponseLimit {
		b.overflow = true
		return n, nil
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}
func (r Request) stdoutOrDiscard() io.Writer {
	if r.Stdout != nil {
		return r.Stdout
	}
	return io.Discard
}
