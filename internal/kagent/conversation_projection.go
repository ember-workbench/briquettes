package kagent

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"
	ka "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	questionRequestLimit = 64 << 10
)

func conversationTask(raw *a2a.Task) (conversations.TaskView, error) {
	return conversationTaskLimit(raw, conversations.TranscriptTextLimit)
}
func conversationTaskLimit(raw *a2a.Task, limit int) (conversations.TaskView, error) {
	if raw == nil || raw.ID == "" || raw.ContextID == "" {
		return conversations.TaskView{}, workitems.ErrUnavailable
	}
	out := conversations.TaskView{ID: string(raw.ID), ContextID: raw.ContextID, Status: conversationStatus(raw.Status.State), Entries: []conversations.Entry{}}
	if raw.Status.State == a2a.TaskStateInputRequired {
		question, err := ka.ParseAskUserRequest(raw.Status.Message)
		if err != nil {
			out.InputUnsupported = true
			out.ContentError = "The pending question could not be read."
		} else if question != nil {
			encoded, _ := json.Marshal(question)
			if len(encoded) > questionRequestLimit || len(question.Questions) == 0 || len(question.Questions) > conversations.QuestionLimit || len(question.ID) > conversations.QuestionIDLimit {
				out.InputUnsupported = true
				out.ContentError = "The pending question exceeds the input display limit."
			} else {
				out.Question = &conversations.QuestionRequest{ID: question.ID, Questions: []conversations.Question{}}
				for _, q := range question.Questions {
					choices := q.Choices
					if choices == nil {
						choices = []string{}
					}
					out.Question.Questions = append(out.Question.Questions, conversations.Question{Text: q.Question, Choices: choices, Multiple: q.Multiple})
				}
			}
		} else if approval, _ := ka.ParseToolApprovalRequest(raw.Status.Message); approval != nil {
			out.InputUnsupported = true
		}
	}
	if t, ok := ka.TaskCreatedAt(raw); ok {
		out.CreatedAt = &t
	}
	seen := map[string]bool{}
	total := 0
	add := func(id, role, kind string, parts []*a2a.Part, carrier a2a.MetadataCarrier) error {
		if seen[id] {
			return nil
		}
		seen[id] = true

		appendEntry := func(entryID, entryKind, text, toolName string) error {
			if text == "" {
				return nil
			}
			remaining := limit - total
			if len(text) > remaining {
				out.ContentTruncated = true
				text = text[:remaining]
				for !utf8.ValidString(text) && len(text) > 0 {
					text = text[:len(text)-1]
				}
			}
			if text == "" {
				return nil
			}
			total += len(text)
			entry := conversations.Entry{
				ID: entryID, Role: role, Kind: entryKind, Text: text, ToolName: toolName,
			}
			if t, ok := ka.TimelinePosition(carrier); ok {
				entry.CreatedAt = &t
			}
			out.Entries = append(out.Entries, entry)
			return nil
		}
		var b strings.Builder
		segment := 0
		flush := func() error {
			entryID := id
			if segment > 0 {
				entryID += "-text-" + strconv.Itoa(segment)
			}
			segment++
			err := appendEntry(entryID, kind, b.String(), "")
			b.Reset()
			return err
		}
		for i, part := range parts {
			if part == nil || ka.IsThought(part) {
				continue
			}
			if activity, ok := ka.ParseToolActivity(part); ok {
				if b.Len() > 0 {
					if err := flush(); err != nil {
						return err
					}
				}
				encoded, err := json.MarshalIndent(part.Data(), "", "  ")
				if err != nil {
					return fmt.Errorf("encode tool activity: %w", err)
				}
				if err := appendEntry(
					id+"-tool-"+strconv.Itoa(i),
					conversations.EntryTool,
					string(encoded),
					strings.TrimSpace(activity.Name),
				); err != nil {
					return err
				}
				continue
			}
			switch content := part.Content.(type) {
			case a2a.Text:
				b.WriteString(string(content))
			case a2a.Data:
				encoded, err := json.MarshalIndent(content.Value, "", "  ")
				if err != nil {
					return err
				}
				b.Write(encoded)
			case a2a.URL:
				parsed, err := url.Parse(string(content))
				if err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" {
					b.WriteString("\nAttachment: " + part.Filename + "\n" + parsed.String() + "\n")
				}
			case a2a.Raw:
				b.WriteString("\nInline attachment: " + part.Filename + " (" + part.MediaType + ")\n")
			}
			if b.Len() > limit {
				out.ContentTruncated = true
			}
		}
		return flush()
	}
	for i, m := range raw.History {
		if m == nil || internalNotice(m) {
			continue
		}
		id := m.ID
		if id == "" {
			id = out.ID + "-message-" + strconv.Itoa(i)
		}
		if err := add(id, conversationMessageSpeaker(m), conversations.EntryMessage, m.Parts, m); err != nil {
			return out, err
		}
	}
	for i, artifact := range raw.Artifacts {
		if artifact == nil {
			continue
		}
		id := string(artifact.ID)
		if id == "" {
			id = strconv.Itoa(i)
		}
		if err := add(out.ID+"-artifact-"+id, conversations.SpeakerAgent, conversations.EntryArtifact, artifact.Parts, artifact); err != nil {
			return out, err
		}
	}
	if m := raw.Status.Message; m != nil && !internalNotice(m) {
		id := m.ID
		if id == "" {
			id = out.ID + "-status"
		}
		if err := add(id, conversationMessageSpeaker(m), conversations.EntryMessage, m.Parts, m); err != nil {
			return out, err
		}
	}
	// Timestamped entries share one native timeline; unknown positions retain their slots.
	positions := []int{}
	positioned := []conversations.Entry{}
	for i, entry := range out.Entries {
		if entry.CreatedAt != nil {
			positions = append(positions, i)
			positioned = append(positioned, entry)
		}
	}
	sort.SliceStable(positioned, func(i, j int) bool { return positioned[i].CreatedAt.Before(*positioned[j].CreatedAt) })
	for i, index := range positions {
		out.Entries[index] = positioned[i]
	}
	return out, nil
}
func conversationStatus(state a2a.TaskState) string {
	switch state {
	case a2a.TaskStateSubmitted:
		return conversations.StatusSubmitted
	case a2a.TaskStateWorking:
		return conversations.StatusWorking
	case a2a.TaskStateInputRequired:
		return conversations.StatusInputRequired
	case a2a.TaskStateAuthRequired:
		return conversations.StatusAuthRequired
	case a2a.TaskStateCompleted:
		return conversations.StatusCompleted
	case a2a.TaskStateFailed:
		return conversations.StatusFailed
	case a2a.TaskStateCanceled:
		return conversations.StatusCanceled
	case a2a.TaskStateRejected:
		return conversations.StatusRejected
	default:
		return conversations.StatusUnknown
	}
}

func conversationMessageSpeaker(message *a2a.Message) string {
	if message.Role == a2a.MessageRoleUser && message.Metadata[conversationSpeakerKey] == conversations.SpeakerSystem {
		return conversations.SpeakerSystem
	}
	switch message.Role {
	case a2a.MessageRoleUser:
		return conversations.SpeakerUser
	case a2a.MessageRoleAgent:
		return conversations.SpeakerAgent
	default:
		return conversations.SpeakerUnknown
	}
}

// internalNotice identifies Briquettes-authored inputs delivered to agents internally.
func internalNotice(message *a2a.Message) bool {
	return message != nil && message.Role == a2a.MessageRoleUser && message.Metadata[conversationSpeakerKey] == conversations.SpeakerSystem
}
