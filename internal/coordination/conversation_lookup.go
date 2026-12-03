package coordination

import (
	"bytes"
	"context"
	"errors"
	"strings"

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
			return workitems.WorkItem{}, publicError(ctx, err)
		}
		for _, execution := range page.Executions {
			payload := execution.GetMemo().GetFields()[conversationMemoKey]
			if payload == nil {
				continue
			}
			var roles map[string]string
			if err := converter.GetDefaultDataConverter().FromPayload(payload, &roles); err != nil {
				return workitems.WorkItem{}, workitems.ErrUnavailable
			}
			if _, ok := roles[sessionID]; !ok {
				continue
			}
			id := execution.GetExecution().GetWorkflowId()
			if !strings.HasPrefix(id, workflowIDPrefix) || len(id) <= len(workflowIDPrefix) {
				return workitems.WorkItem{}, workitems.ErrUnavailable
			}
			item, err := s.GetWorkItem(ctx, id[len(workflowIDPrefix):])
			if err != nil {
				return item, err
			}
			if _, ok := conversationRoles(item)[sessionID]; ok {
				return item, nil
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
