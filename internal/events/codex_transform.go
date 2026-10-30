package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	codexTransformVersion = 3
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
	codexItemCollab       = "collab_tool_call"
	codexItemReasoning    = "reasoning"
	codexItemSearch       = "web_search"
	codexItemPlan         = "todo_list"
)

// CodexTransformer interprets supported Codex JSONL originals as normalized agent events.
type CodexTransformer struct{}

// Version identifies this transform's interpretation logic for generation selection.
func (CodexTransformer) Version() int { return codexTransformVersion }

// Transform interprets a supported original while retaining its source-record attribution.
func (CodexTransformer) Transform(ctx context.Context, record Record, body []byte) (TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return TransformResult{}, err
	}
	if record.Format != CodexJSONL || record.FormatVersion != CodexVersion {
		return TransformResult{}, ErrUnsupported
	}
	var message struct {
		Type     string          `json:"type"`
		Item     json.RawMessage `json:"item"`
		Usage    *Usage          `json:"usage"`
		Message  string          `json:"message"`
		Error    *ErrorPayload   `json:"error"`
		ThreadID string          `json:"thread_id"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return TransformResult{}, fmt.Errorf("%w: Codex JSON: %v", ErrInvalid, err)
	}
	event, err := payloadEvent(message.Type, struct{}{})
	if err != nil {
		return TransformResult{}, err
	}
	switch message.Type {
	case codexThreadStarted:
		event, err = payloadEvent(message.Type, struct {
			ID string `json:"id"`
		}{message.ThreadID})
		return TransformResult{Events: []Event{event}}, err
	case codexTurnStarted:
		return TransformResult{Events: []Event{event}}, nil
	case codexTurnFailed, codexError:
		text := message.Message
		if message.Error != nil {
			text = message.Error.Message
		}
		event, err = payloadEvent(message.Type, ErrorPayload{Message: text})
		return TransformResult{Events: []Event{event}}, err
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
			ID                string          `json:"id"`
			Type              string          `json:"type"`
			Text              string          `json:"text"`
			Command           string          `json:"command"`
			Output            string          `json:"aggregated_output"`
			ExitCode          *int            `json:"exit_code"`
			Status            string          `json:"status"`
			Changes           []FileChange    `json:"changes"`
			Server            string          `json:"server"`
			Tool              string          `json:"tool"`
			Arguments         json.RawMessage `json:"arguments"`
			Result            json.RawMessage `json:"result"`
			Error             *ErrorPayload   `json:"error"`
			Query             string          `json:"query"`
			Queries           []string        `json:"queries"`
			Items             []PlanEntry     `json:"items"`
			Message           string          `json:"message"`
			Prompt            json.RawMessage `json:"prompt"`
			SenderThreadID    string          `json:"sender_thread_id"`
			ReceiverThreadIDs []string        `json:"receiver_thread_ids"`
			AgentsStates      json.RawMessage `json:"agents_states"`
		}
		if err := json.Unmarshal(message.Item, &item); err != nil || item.ID == "" {
			return TransformResult{}, fmt.Errorf("%w: malformed Codex item", ErrInvalid)
		}
		phase := map[string]string{codexItemStarted: itemPhaseStarted, codexItemUpdated: itemPhaseUpdated, codexItemCompleted: itemPhaseCompleted}[message.Type]
		switch item.Type {
		case codexItemMessage, codexItemReasoning:
			kind := normalizedMessage
			if item.Type == codexItemReasoning {
				kind = normalizedReasoning
			}
			event, err = itemEvent(kind, phase, MessageItem{ID: item.ID, Text: item.Text})
		case codexItemCommand:
			event, err = itemEvent(normalizedCommand, phase, CommandItem{ID: item.ID, Command: item.Command, Output: item.Output, ExitCode: item.ExitCode, Status: item.Status})
		case codexItemFiles:
			event, err = itemEvent(normalizedFiles, phase, FilesItem{ID: item.ID, Changes: item.Changes, Status: item.Status})
		case codexItemTool:
			output := item.Result
			failed := item.Status == "failed" || item.Error != nil
			if item.Error != nil {
				output, err = json.Marshal(item.Error)
				if err != nil {
					return TransformResult{}, err
				}
			}
			event, err = itemEvent(normalizedTool, phase, ToolItem{ID: item.ID, Name: strings.Trim(strings.Join([]string{item.Server, item.Tool}, "/"), "/"), Input: item.Arguments, Output: output, IsError: failed, Status: item.Status})
		case codexItemCollab:
			input, marshalErr := json.Marshal(struct {
				Prompt            json.RawMessage `json:"prompt,omitempty"`
				SenderThreadID    string          `json:"sender_thread_id,omitempty"`
				ReceiverThreadIDs []string        `json:"receiver_thread_ids,omitempty"`
			}{item.Prompt, item.SenderThreadID, item.ReceiverThreadIDs})
			if marshalErr != nil {
				return TransformResult{}, marshalErr
			}
			event, err = itemEvent(normalizedTool, phase, ToolItem{ID: item.ID, Name: item.Tool, Input: input, Output: item.AgentsStates, IsError: item.Status == "failed", Status: item.Status})
		case codexItemSearch:
			query := item.Query
			if query == "" {
				query = strings.Join(item.Queries, "\n")
			}
			event, err = itemEvent(normalizedSearch, phase, SearchItem{ID: item.ID, Query: query})
		case codexItemPlan:
			event, err = itemEvent(normalizedPlan, phase, PlanItem{ID: item.ID, Items: item.Items})
		case codexError:
			event, err = payloadEvent(codexError, ErrorPayload{Message: item.Message})
		default:
			return TransformResult{}, ErrUnsupported
		}
		return TransformResult{Events: []Event{event}}, err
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
