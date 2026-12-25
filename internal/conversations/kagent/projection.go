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

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
)

const (
	questionRequestLimit = 64 << 10
)

func conversationTask(raw *a2a.Task) (conversations.TaskView, error) {
	return conversationTaskLimit(raw, conversations.TranscriptTextLimit)
}
func conversationTaskLimit(raw *a2a.Task, limit int) (conversations.TaskView, error) {
	if raw == nil || raw.ID == "" || raw.ContextID == "" {
		return conversations.TaskView{}, apperr.ErrUnavailable
	}
	out := conversations.TaskView{ID: string(raw.ID), ContextID: raw.ContextID, Status: conversationStatus(raw.Status.State), Entries: []conversations.Entry{}}
	if raw.Status.State == a2a.TaskStateInputRequired {
		projectPendingInput(&out, raw.Status.Message)
	}
	if t, ok := ka.TaskCreatedAt(raw); ok {
		out.CreatedAt = &t
	}
	projection := transcriptProjection{task: &out, limit: limit, seen: map[string]bool{}}
	if err := projection.addTaskContent(raw); err != nil {
		return out, err
	}
	orderTranscript(out.Entries)
	return out, nil
}

func projectPendingInput(out *conversations.TaskView, message *a2a.Message) {
	question, err := ka.ParseAskUserRequest(message)
	if err != nil {
		out.InputUnsupported = true
		out.ContentError = "The pending question could not be read."
		return
	}
	if question == nil {
		approval, _ := ka.ParseToolApprovalRequest(message)
		out.InputUnsupported = approval != nil
		return
	}
	encoded, _ := json.Marshal(question)
	if len(encoded) > questionRequestLimit || len(question.Questions) == 0 || len(question.Questions) > conversations.QuestionLimit || len(question.ID) > conversations.QuestionIDLimit {
		out.InputUnsupported = true
		out.ContentError = "The pending question exceeds the input display limit."
		return
	}
	out.Question = &conversations.QuestionRequest{ID: question.ID, Questions: make([]conversations.Question, 0, len(question.Questions))}
	for _, q := range question.Questions {
		choices := q.Choices
		if choices == nil {
			choices = []string{}
		}
		out.Question.Questions = append(out.Question.Questions, conversations.Question{Text: q.Question, Choices: choices, Multiple: q.Multiple})
	}
}

type transcriptProjection struct {
	task  *conversations.TaskView
	limit int
	total int
	seen  map[string]bool
}

func (p *transcriptProjection) addTaskContent(raw *a2a.Task) error {
	for i, message := range raw.History {
		if message == nil || internalNotice(message) {
			continue
		}
		id := message.ID
		if id == "" {
			id = p.task.ID + "-message-" + strconv.Itoa(i)
		}
		if err := p.addMessage(id, message); err != nil {
			return err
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
		entry := conversations.Entry{
			ID: p.task.ID + "-artifact-" + id, Role: conversations.SpeakerAgent, Kind: conversations.EntryArtifact,
		}
		if err := p.addParts(entry, artifact.Parts, artifact); err != nil {
			return err
		}
	}
	if message := raw.Status.Message; message != nil && !internalNotice(message) {
		id := message.ID
		if id == "" {
			id = p.task.ID + "-status"
		}
		return p.addMessage(id, message)
	}
	return nil
}

func (p *transcriptProjection) addMessage(id string, message *a2a.Message) error {
	entry := conversations.Entry{ID: id, Role: conversationMessageSpeaker(message), Kind: conversations.EntryMessage}
	return p.addParts(entry, message.Parts, message)
}

func (p *transcriptProjection) addParts(base conversations.Entry, parts []*a2a.Part, carrier a2a.MetadataCarrier) error {
	if p.seen[base.ID] {
		return nil
	}
	p.seen[base.ID] = true
	if t, ok := ka.TimelinePosition(carrier); ok {
		base.CreatedAt = &t
	}

	var text strings.Builder
	segment := 0
	flush := func() {
		entry := base
		if segment > 0 {
			entry.ID += "-text-" + strconv.Itoa(segment)
		}
		segment++
		entry.Text = text.String()
		p.appendEntry(entry)
		text.Reset()
	}
	for i, part := range parts {
		if part == nil || ka.IsThought(part) {
			continue
		}
		if activity, ok := ka.ParseToolActivity(part); ok {
			if text.Len() > 0 {
				flush()
			}
			encoded, err := json.MarshalIndent(part.Data(), "", "  ")
			if err != nil {
				return fmt.Errorf("encode tool activity: %w", err)
			}
			entry := base
			entry.ID += "-tool-" + strconv.Itoa(i)
			entry.Kind = conversations.EntryTool
			entry.Text = string(encoded)
			entry.ToolName = strings.TrimSpace(activity.Name)
			p.appendEntry(entry)
			continue
		}
		if err := writeTranscriptPart(&text, part); err != nil {
			return err
		}
		if text.Len() > p.limit {
			p.task.ContentTruncated = true
		}
	}
	flush()
	return nil
}

func writeTranscriptPart(text *strings.Builder, part *a2a.Part) error {
	switch content := part.Content.(type) {
	case a2a.Text:
		text.WriteString(string(content))
	case a2a.Data:
		encoded, err := json.MarshalIndent(content.Value, "", "  ")
		if err != nil {
			return err
		}
		text.Write(encoded)
	case a2a.URL:
		parsed, err := url.Parse(string(content))
		if err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" {
			text.WriteString("\nAttachment: " + part.Filename + "\n" + parsed.String() + "\n")
		}
	case a2a.Raw:
		text.WriteString("\nInline attachment: " + part.Filename + " (" + part.MediaType + ")\n")
	}
	return nil
}

func (p *transcriptProjection) appendEntry(entry conversations.Entry) {
	if entry.Text == "" {
		return
	}
	remaining := p.limit - p.total
	if len(entry.Text) > remaining {
		p.task.ContentTruncated = true
		entry.Text = entry.Text[:remaining]
		for len(entry.Text) > 0 && !utf8.ValidString(entry.Text) {
			entry.Text = entry.Text[:len(entry.Text)-1]
		}
	}
	if entry.Text != "" {
		p.total += len(entry.Text)
		p.task.Entries = append(p.task.Entries, entry)
	}
}

// Timestamped entries share one native timeline; unknown positions retain their slots.
func orderTranscript(entries []conversations.Entry) {
	positions := []int{}
	positioned := []conversations.Entry{}
	for i, entry := range entries {
		if entry.CreatedAt != nil {
			positions = append(positions, i)
			positioned = append(positioned, entry)
		}
	}
	sort.SliceStable(positioned, func(i, j int) bool { return positioned[i].CreatedAt.Before(*positioned[j].CreatedAt) })
	for i, index := range positions {
		entries[index] = positioned[i]
	}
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
