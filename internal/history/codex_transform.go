package history

import (
	"context"
	"encoding/json"
	"fmt"
)

const (
	codexTransformVersion = 1
	codexThreadStarted    = "thread.started"
	codexTurnStarted      = "turn.started"
	codexTurnCompleted    = "turn.completed"
	codexTurnFailed       = "turn.failed"
	codexItemStarted      = "item.started"
	codexItemUpdated      = "item.updated"
	codexItemCompleted    = "item.completed"
	codexError            = "error"
	codexItemMessage      = "agent_message"
	codexItemCommand      = "command_execution"
	codexItemFiles        = "file_change"
	codexItemTool         = "mcp_tool_call"
	codexItemReasoning    = "reasoning"
	codexItemSearch       = "web_search"
	codexItemPlan         = "todo_list"
	normalizedMessage     = "message"
	normalizedCommand     = "command"
	normalizedFiles       = "files"
	normalizedTool        = "tool"
	normalizedReasoning   = "reasoning"
	normalizedSearch      = "search"
	normalizedPlan        = "plan"
	itemPhaseStarted      = "started"
	itemPhaseUpdated      = "updated"
	itemPhaseCompleted    = "completed"
)

type CodexTransformer struct{}

func (CodexTransformer) Version() int { return codexTransformVersion }
func (CodexTransformer) Transform(ctx context.Context, record Record, body []byte) (TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return TransformResult{}, err
	}
	if record.Format != CodexJSONL || record.FormatVersion != CodexVersion {
		return TransformResult{}, ErrUnsupported
	}
	var message struct {
		Type  string          `json:"type"`
		Item  json.RawMessage `json:"item"`
		Usage *Usage          `json:"usage"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return TransformResult{}, fmt.Errorf("%w: Codex JSON: %v", ErrInvalid, err)
	}
	event := Event{Type: message.Type, Payload: json.RawMessage(body)}
	switch message.Type {
	case codexThreadStarted, codexTurnStarted, codexTurnFailed, codexError:
		return TransformResult{Events: []Event{event}}, nil
	case codexTurnCompleted:
		if message.Usage == nil {
			return TransformResult{}, fmt.Errorf("%w: missing usage", ErrInvalid)
		}
		usage := *message.Usage
		if err := validateUsage(usage); err != nil {
			return TransformResult{}, err
		}
		usage.Known = usage.InputTokens != nil || usage.CachedInputTokens != nil || usage.OutputTokens != nil || usage.CacheWriteInputTokens != nil || usage.ReasoningOutputTokens != nil
		usage.Complete = usage.InputTokens != nil && usage.CachedInputTokens != nil && usage.OutputTokens != nil
		payload, err := json.Marshal(UsageReport{Scope: UsageScopeTurn, Usage: usage})
		if err != nil {
			return TransformResult{}, err
		}
		return TransformResult{Events: []Event{event, {Type: UsageReported, Payload: payload}}}, nil
	case codexItemStarted, codexItemUpdated, codexItemCompleted:
		var item struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		}
		if err := json.Unmarshal(message.Item, &item); err != nil || item.ID == "" {
			return TransformResult{}, fmt.Errorf("%w: malformed Codex item", ErrInvalid)
		}
		var kind string
		switch item.Type {
		case codexItemMessage:
			kind = normalizedMessage
		case codexItemCommand:
			kind = normalizedCommand
		case codexItemFiles:
			kind = normalizedFiles
		case codexItemTool:
			kind = normalizedTool
		case codexItemReasoning:
			kind = normalizedReasoning
		case codexItemSearch:
			kind = normalizedSearch
		case codexItemPlan:
			kind = normalizedPlan
		case codexError:
			kind = codexError
		default:
			return TransformResult{}, ErrUnsupported
		}
		phase := map[string]string{codexItemStarted: itemPhaseStarted, codexItemUpdated: itemPhaseUpdated, codexItemCompleted: itemPhaseCompleted}[message.Type]
		event.Type = kind + "." + phase
		return TransformResult{Events: []Event{event}}, nil
	default:
		return TransformResult{}, ErrUnsupported
	}
}

func validateUsage(usage Usage) error {
	for _, count := range []*int64{usage.InputTokens, usage.CachedInputTokens, usage.CacheWriteInputTokens, usage.OutputTokens, usage.ReasoningOutputTokens} {
		if count != nil && *count < 0 {
			return fmt.Errorf("%w: negative token usage", ErrInvalid)
		}
	}
	return nil
}
