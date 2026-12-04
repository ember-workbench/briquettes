package coordination

import (
	"bytes"
	"context"
	"errors"
	"strings"

	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	conversationMemoKey            = "briquettes_conversations"
	conversationVisibilityPageSize = 100
)

func conversationRoles(item workitems.WorkItem) map[string]string {
	roles := map[string]string{item.Foreman.SessionID: conversations.RoleForeman}
	for role, expert := range item.Experts {
		if expert.SessionID != "" {
			roles[expert.SessionID] = role
		}
	}
	return roles
}
func publishConversations(ctx workflow.Context, item workitems.WorkItem) error {
	return workflow.UpsertMemo(ctx, map[string]any{conversationMemoKey: conversationRoles(item)})
}

// FindConversationWorkItem resolves an owner by deterministic ID, or uses
// lightweight retained visibility metadata to locate an expert's owning item.
// Only the matched workflow is queried; unrelated histories cannot disable a chat.
// Expert membership is rechecked against authoritative state after lookup.
func (s *Service) FindConversationWorkItem(ctx context.Context, sessionID string) (workitems.WorkItem, error) {
	if !workitems.ValidID(sessionID) {
		return workitems.WorkItem{}, workitems.ErrInvalid
	}
	own, err := s.GetWorkItem(ctx, creationID(sessionID))
	if err == nil && own.Foreman.SessionID == sessionID {
		return own, nil
	}
	if err != nil && !errors.Is(err, workitems.ErrNotFound) {
		return workitems.WorkItem{}, err
	}
	request := &workflowservice.ListWorkflowExecutionsRequest{Query: workItemVisibilityQuery, PageSize: conversationVisibilityPageSize}
	for {
		page, err := s.Client.ListWorkflow(ctx, request)
		if err != nil {
			return workitems.WorkItem{}, classifyError(err)
		}
		for _, execution := range page.Executions {
			item, err := s.conversationCandidate(ctx, execution, sessionID)
			if err != nil {
				return workitems.WorkItem{}, err
			}
			if item != nil {
				return *item, nil
			}
		}
		if len(page.NextPageToken) > 0 && bytes.Equal(page.NextPageToken, request.NextPageToken) {
			return workitems.WorkItem{}, workitems.ErrUnavailable
		}
		if len(page.NextPageToken) == 0 {
			return workitems.WorkItem{}, workitems.ErrNotFound
		}
		request.NextPageToken = page.NextPageToken
	}
}

// conversationCandidate queries only a visibility match and rechecks its recorded
// membership. A stale memo association is not an authoritative match.
func (s *Service) conversationCandidate(ctx context.Context, execution *workflowpb.WorkflowExecutionInfo, sessionID string) (*workitems.WorkItem, error) {
	payload := execution.GetMemo().GetFields()[conversationMemoKey]
	if payload == nil {
		return nil, nil
	}
	var roles map[string]string
	if err := converter.GetDefaultDataConverter().FromPayload(payload, &roles); err != nil {
		return nil, workitems.ErrUnavailable
	}
	if _, ok := roles[sessionID]; !ok {
		return nil, nil
	}
	id := execution.GetExecution().GetWorkflowId()
	if !strings.HasPrefix(id, workflowIDPrefix) || len(id) <= len(workflowIDPrefix) {
		return nil, workitems.ErrUnavailable
	}
	item, err := s.GetWorkItem(ctx, id[len(workflowIDPrefix):])
	if err != nil {
		return nil, err
	}
	if !sandboxConversation(item, sessionID) {
		return nil, nil
	}
	return &item, nil
}
