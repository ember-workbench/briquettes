package kagent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"
)

// resultFromTask preserves the final answer for application-level validation.
// It never searches earlier answers for JSON that happens to validate.
func resultFromTask(task *a2a.Task) ([]byte, error) {
	if task.Status.State != a2a.TaskStateCompleted {
		if task.Status.Message != nil {
			return answerFromParts(task.Status.Message.Parts)
		}
		return nil, nil
	}
	found, err := lastArtifactAnswer(task)
	if err != nil || found != nil {
		return found, err
	}
	if message := task.Status.Message; message != nil && message.Role == a2a.MessageRoleAgent {
		found, err = answerFromParts(message.Parts)
		if err != nil || found != nil {
			return found, err
		}
	}
	found, err = lastHistoryAnswer(task)
	if err != nil || found != nil {
		return found, err
	}
	return nil, fmt.Errorf("agent returned no answer")
}

func lastArtifactAnswer(task *a2a.Task) ([]byte, error) {
	var found []byte
	var position time.Time
	var positioned bool
	for _, artifact := range task.Artifacts {
		if artifact == nil {
			continue
		}
		body, err := answerFromParts(artifact.Parts)
		if err != nil {
			return nil, err
		}
		if body == nil {
			continue
		}
		next, hasPosition := kagenta2a.TimelinePosition(artifact)
		if found != nil && positioned && hasPosition && next.Before(position) {
			continue
		}
		found, position, positioned = body, next, hasPosition
	}
	return found, nil
}

func lastHistoryAnswer(task *a2a.Task) ([]byte, error) {
	for _, message := range slices.Backward(task.History) {
		if message == nil || message.Role != a2a.MessageRoleAgent {
			continue
		}
		found, err := answerFromParts(message.Parts)
		if err != nil {
			return nil, err
		}
		if found != nil {
			return found, nil
		}
	}
	return nil, nil
}

func answerFromParts(parts []*a2a.Part) ([]byte, error) {
	var text strings.Builder
	var data []byte
	for _, part := range parts {
		if part == nil || kagenta2a.IsThought(part) {
			continue
		}
		if kind, _ := part.Metadata[kagenta2a.PartTypeMetadataKey].(string); kind != "" {
			continue
		}
		switch content := part.Content.(type) {
		case a2a.Text:
			value := part.Text()
			if len(value) > responseLimit-text.Len() {
				return nil, fmt.Errorf("agent answer exceeds size limit")
			}
			text.WriteString(value)
		case a2a.Data:
			if data != nil {
				return nil, fmt.Errorf("agent returned multiple data answers")
			}
			var err error
			data, err = json.Marshal(content.Value)
			if err != nil {
				return nil, fmt.Errorf("encode agent answer: %w", err)
			}
			if len(data) > responseLimit {
				return nil, fmt.Errorf("agent answer exceeds size limit")
			}
		}
	}
	if data != nil {
		return data, nil
	}
	if text.Len() != 0 {
		return []byte(text.String()), nil
	}
	return nil, nil
}
