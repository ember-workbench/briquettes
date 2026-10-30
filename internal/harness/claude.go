package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

const (
	claudeCommand       = "claude"
	claudeResponseLimit = 16 << 20
	claudeResultType    = "result"
)

type claudeResult struct {
	Type             string          `json:"type"`
	IsError          *bool           `json:"is_error"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

func (briquettes *Briquettes) runClaude(ctx context.Context, request Request) (string, error) {
	var configured *agentconfig.ClaudeOptions
	if request.Runtime != nil {
		configured = request.Runtime.Claude
	}
	policy := configured.WithDefaults()
	args := []string{"--print", "--output-format", "stream-json", "--verbose", "--permission-mode", policy.PermissionMode, "--tools", strings.Join(policy.Tools, ",")}
	args = append(args, claudeRuntimeArgs(request)...)

	if len(request.ResultSchema) > 0 {
		args = append(args, "--json-schema", string(request.ResultSchema))
	}
	if briquettes.config.Model != "" {
		args = append(args, "--model", briquettes.config.Model)
	}
	// Capture drains the complete transcript; this writer keeps one bounded line
	// and the final result, never the accumulated conversation.
	response := &claudeResponse{}
	request.Stdout = io.MultiWriter(request.stdoutOrDiscard(), response)
	if err := briquettes.execute(ctx, request, claudeCommand, args); err != nil {
		return "", err
	}
	output := response.Bytes()
	if response.overflow {
		return "", fmt.Errorf("Claude response exceeds size limit")
	}
	return decodeClaudeResult(output, len(request.ResultSchema) > 0)
}

func decodeClaudeResult(output []byte, structured bool) (string, error) {
	var result claudeResult
	if json.Unmarshal(bytes.TrimSpace(output), &result) != nil || result.Type != claudeResultType || result.IsError == nil {
		return "", errors.New("Claude did not return a usable JSON result")
	}
	if *result.IsError {
		return "", errors.New("Claude reported an execution error")
	}
	if structured && len(result.StructuredOutput) > 0 && !bytes.Equal(result.StructuredOutput, []byte("null")) {
		return string(result.StructuredOutput), nil
	}
	if result.Result != "" {
		return result.Result, nil
	}
	return "", errors.New("Claude did not return a usable JSON result")
}

type claudeResponse struct {
	line       []byte
	terminal   []byte
	overflow   bool
	discarding bool
}

// Write buffers Claude output while retaining stream framing.
func (b *claudeResponse) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		end := bytes.IndexByte(p, '\n')
		part := p
		if end >= 0 {
			part = p[:end]
		}
		if !b.discarding {
			if len(b.line)+len(part) > claudeResponseLimit {
				b.overflow = true
				b.discarding = true
				b.line = nil
			} else {
				b.line = append(b.line, part...)
			}
		}
		if end < 0 {
			break
		}
		b.consumeLine()
		b.discarding = false
		p = p[end+1:]
	}
	// Parsing errors cannot stop pipe draining or change process supervision.
	return n, nil
}
func (b *claudeResponse) consumeLine() {
	var header struct {
		Type string `json:"type"`
	}
	if !b.discarding && json.Unmarshal(b.line, &header) == nil && header.Type == claudeResultType {
		b.terminal = append(b.terminal[:0], b.line...)
	}
	b.line = b.line[:0]
}

// Bytes returns the last observed terminal Claude result, consuming any final buffered line.
func (b *claudeResponse) Bytes() []byte {
	if len(b.line) > 0 {
		b.consumeLine()
	}
	return b.terminal
}
func (r Request) stdoutOrDiscard() io.Writer {
	if r.Stdout != nil {
		return r.Stdout
	}
	return io.Discard
}
