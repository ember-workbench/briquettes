package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/triage"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	toolSendTriageMessage = "send_triage_message"
	toolGetTriageResponse = "get_triage_response"
	toolFindWorkItems     = "find_work_items"
	toolGetWorkItem       = "get_work_item"
	toolCreateWorkItem    = "create_work_item"
	toolCompleteWorkItem  = "complete_work_item"
)

type empty struct{}
type itemRequest struct {
	WorkItemID string `json:"work_item_id"`
}
type createdItem struct {
	WorkItemID string `json:"work_item_id"`
}

func registerTools(server *mcp.Server, service Service) {
	addTool(server, &mcp.Tool{Name: toolSendTriageMessage, Description: "Send a message to triage for your existing open work item. Create the work item first. Only your message is sent; include the context triage needs. This call returns response_id after acceptance, before the answer is ready. Later messages continue the same triage conversation. Use get_triage_response to retrieve the answer; do not blindly repeat an uncertain send.", InputSchema: toolSchema(toolSendTriageMessage)}, func(ctx context.Context, r triage.MessageRequest, a workitems.Attribution) (triage.MessageResponse, error) {
		if err := triage.ValidateMessage(r); err != nil {
			return triage.MessageResponse{}, err
		}
		return service.SendTriageMessage(ctx, r, a)
	})
	addTool(server, &mcp.Tool{Name: toolGetTriageResponse, Description: "Read the status and available answer for response_id returned by send_triage_message. Pending means triage is still working; check again later. Completed includes triage's free-form response. This reads the selected response, starts no work, and does not complete the work item. Interpret the answer before explicitly completing your item.", InputSchema: toolSchema(toolGetTriageResponse)}, func(ctx context.Context, r triage.ResponseRequest, a workitems.Attribution) (triage.Response, error) {
		if err := triage.ValidateResponse(r); err != nil {
			return triage.Response{}, err
		}
		return service.GetTriageResponse(ctx, r, a)
	})
	addTool(server, &mcp.Tool{Name: toolFindWorkItems, Description: "Return all retained Briquettes work items. Each item identifies its owning foreman conversation.", InputSchema: toolSchema(toolFindWorkItems)}, func(ctx context.Context, _ empty, _ workitems.Attribution) (briquettesapi.WorkItemCollection, error) {
		items, err := service.FindWorkItems(ctx)
		if items == nil {
			items = []workitems.WorkItem{}
		}
		if err != nil {
			return briquettesapi.WorkItemCollection{}, err
		}
		result := briquettesapi.WorkItemCollection{Items: make([]briquettesapi.WorkItem, 0, len(items))}
		for _, item := range items {
			wire, err := itemToWire(item)
			if err != nil {
				return result, err
			}
			result.Items = append(result.Items, wire)
		}
		return result, nil
	})
	addTool(server, &mcp.Tool{Name: toolGetWorkItem, Description: "Read ticket state and retained conversation/task references by work-item ID.", InputSchema: toolSchema(toolGetWorkItem)}, func(ctx context.Context, r itemRequest, _ workitems.Attribution) (briquettesapi.WorkItem, error) {
		if !workitems.ValidID(r.WorkItemID) {
			return briquettesapi.WorkItem{}, workitems.ErrInvalid
		}
		item, err := service.GetWorkItem(ctx, r.WorkItemID)
		if err != nil {
			return briquettesapi.WorkItem{}, err
		}
		return itemToWire(item)
	})
	addTool(server, &mcp.Tool{Name: toolCreateWorkItem, Description: "Create your work item before messaging experts, supplying title, description, and a configured repository name. Your current conversation is bound automatically. One item belongs to this conversation; equal creation retries return the same item and conflicting fields fail.", InputSchema: toolSchema(toolCreateWorkItem)}, func(ctx context.Context, r workitems.CreateRequest, a workitems.Attribution) (createdItem, error) {
		if err := workitems.ValidateCreate(r); err != nil {
			return createdItem{}, err
		}
		id, err := service.CreateWorkItem(ctx, r, a)
		return createdItem{WorkItemID: id}, err
	})
	addTool(server, &mcp.Tool{Name: toolCompleteWorkItem, Description: "Explicitly complete a work item with a summary when its goal is satisfied. Completing an agent task does not complete an item.", InputSchema: toolSchema(toolCompleteWorkItem)}, func(ctx context.Context, r workitems.CompleteRequest, a workitems.Attribution) (briquettesapi.WorkItem, error) {
		if !workitems.ValidID(r.WorkItemID) {
			return briquettesapi.WorkItem{}, workitems.ErrInvalid
		}
		if err := workitems.ValidateSummary(r.Summary); err != nil {
			return briquettesapi.WorkItem{}, err
		}
		item, err := service.CompleteWorkItem(ctx, r, a)
		if err != nil {
			return briquettesapi.WorkItem{}, err
		}
		return itemToWire(item)
	})
}

func itemToWire(item workitems.WorkItem) (briquettesapi.WorkItem, error) {
	var wire briquettesapi.WorkItem
	body, err := json.Marshal(item)
	if err != nil {
		return wire, err
	}
	err = json.Unmarshal(body, &wire)
	return wire, err
}
