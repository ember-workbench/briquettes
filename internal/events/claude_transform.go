package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	claudeTransformVersion = 2
	claudeTypeSystem       = "system"
	claudeTypeAssistant    = "assistant"
	claudeTypeUser         = "user"
	claudeTypeResult       = "result"
	claudeInit             = "init"
	claudeThinkingTokens   = "thinking_tokens"
	claudeBlockText        = "text"
	claudeBlockThinking    = "thinking"
	claudeBlockToolUse     = "tool_use"
	claudeBlockToolResult  = "tool_result"
	toolStatusRunning      = "in_progress"
	toolStatusCompleted    = "completed"
	toolStatusFailed       = "failed"
)

type claudeUsage struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
}

type claudeMessage struct {
	Type      string       `json:"type"`
	Subtype   string       `json:"subtype"`
	UUID      string       `json:"uuid"`
	SessionID string       `json:"session_id"`
	Error     string       `json:"error"`
	IsError   *bool        `json:"is_error"`
	Errors    []string     `json:"errors"`
	Result    string       `json:"result"`
	Usage     *claudeUsage `json:"usage"`
	Message   struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      *string         `json:"text"`
	Thinking  *string         `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// ClaudeTransformer interprets complete CLI records, not Anthropic SSE deltas.
// It is stateless so original records can be interpreted independently.
type ClaudeTransformer struct{}

// Version identifies this transform's interpretation logic for generation selection.
func (ClaudeTransformer) Version() int { return claudeTransformVersion }

// Transform interprets a supported original while retaining its source-record attribution.
func (ClaudeTransformer) Transform(ctx context.Context, record Record, body []byte) (TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return TransformResult{}, err
	}
	if record.Format != ClaudeJSONL || record.FormatVersion != ClaudeVersion {
		return TransformResult{}, ErrUnsupported
	}
	var message claudeMessage
	if err := json.Unmarshal(body, &message); err != nil {
		return TransformResult{}, fmt.Errorf("%w: Claude JSON: %v", ErrInvalid, err)
	}
	switch message.Type {
	case claudeTypeSystem:
		if message.Subtype == claudeThinkingTokens {
			// Known progress telemetry is retained in the original record. These
			// estimates are neither a displayed reasoning block nor final usage.
			return TransformResult{}, nil
		}
		if message.Subtype != claudeInit {
			return TransformResult{}, ErrUnsupported
		}
		if message.SessionID == "" {
			return TransformResult{}, fmt.Errorf("%w: missing Claude session identity", ErrInvalid)
		}
		event, err := payloadEvent(ThreadStarted, struct {
			ID string `json:"id"`
		}{message.SessionID})
		return TransformResult{Events: []Event{event}}, err
	case claudeTypeAssistant, claudeTypeUser:
		return transformClaudeBlocks(message)
	case claudeTypeResult:
		return transformClaudeResult(message)
	default:
		return TransformResult{}, ErrUnsupported
	}
}

func transformClaudeBlocks(message claudeMessage) (TransformResult, error) {
	var blocks []claudeBlock
	if message.Type == claudeTypeUser && len(message.Message.Content) > 0 && message.Message.Content[0] == '"' {
		return TransformResult{}, nil // The initial prompt is already session.context.
	}
	if err := json.Unmarshal(message.Message.Content, &blocks); err != nil || blocks == nil {
		return TransformResult{}, fmt.Errorf("%w: malformed Claude content", ErrInvalid)
	}
	result := TransformResult{}
	identity := message.UUID
	if identity == "" {
		identity = message.Message.ID
	}
	for index, block := range blocks {
		var event Event
		var err error
		if message.Type == claudeTypeUser && block.Type != claudeBlockToolResult {
			continue
		}
		switch block.Type {
		case claudeBlockText, claudeBlockThinking:
			text := block.Text
			kind := normalizedMessage
			if block.Type == claudeBlockThinking {
				kind = normalizedReasoning
				text = block.Thinking
			}
			if text == nil || identity == "" {
				return TransformResult{}, fmt.Errorf("%w: Claude text or identity missing", ErrInvalid)
			}
			event, err = itemEvent(kind, itemPhaseCompleted, MessageItem{ID: identity + ":" + strconv.Itoa(index), Text: *text})
		case claudeBlockToolUse:
			if block.ID == "" || block.Name == "" || len(block.Input) == 0 {
				return TransformResult{}, fmt.Errorf("%w: malformed Claude tool use", ErrInvalid)
			}
			event, err = itemEvent(normalizedTool, itemPhaseStarted, ToolItem{ID: block.ID, Name: block.Name, Input: block.Input, Status: toolStatusRunning})
		case claudeBlockToolResult:
			if block.ToolUseID == "" {
				return TransformResult{}, fmt.Errorf("%w: missing Claude tool result identity", ErrInvalid)
			}
			status := toolStatusCompleted
			if block.IsError {
				status = toolStatusFailed
			}
			event, err = itemEvent(normalizedTool, itemPhaseCompleted, ToolItem{ID: block.ToolUseID, Output: block.Content, IsError: block.IsError, Status: status})
		default:
			return TransformResult{}, ErrUnsupported
		}
		if err != nil {
			return TransformResult{}, err
		}
		result.Events = append(result.Events, event)
	}
	if message.Error != "" {
		event, err := payloadEvent(AgentError, ErrorPayload{Message: message.Error})
		if err != nil {
			return TransformResult{}, err
		}
		result.Events = append(result.Events, event)
	}
	return result, nil
}

func transformClaudeResult(message claudeMessage) (TransformResult, error) {
	if message.IsError == nil {
		return TransformResult{}, fmt.Errorf("%w: missing Claude result status", ErrInvalid)
	}
	kind := TurnCompleted
	var payload any = struct{}{}
	if *message.IsError {
		kind = TurnFailed
		text := strings.Join(message.Errors, "\n")
		if text == "" {
			text = message.Result
		}
		if text == "" {
			text = message.Subtype
		}
		payload = ErrorPayload{Message: text}
	}
	terminal, err := payloadEvent(kind, payload)
	if err != nil {
		return TransformResult{}, err
	}
	usage := Usage{}
	if message.Usage != nil {
		native := message.Usage
		usage = Usage{InputTokens: native.Input, OutputTokens: native.Output, CachedInputTokens: native.CacheRead, CacheWriteInputTokens: native.CacheWrite}
		if err := validateUsage(usage); err != nil {
			return TransformResult{}, err
		}
		usage.Known = native.Input != nil || native.Output != nil || native.CacheRead != nil || native.CacheWrite != nil
		usage.Complete = native.Input != nil && native.Output != nil && native.CacheRead != nil && native.CacheWrite != nil
	}
	usageEvent, err := payloadEvent(UsageReported, UsageReport{Scope: UsageScopeSession, Usage: usage})
	return TransformResult{Events: []Event{terminal, usageEvent}}, err
}
