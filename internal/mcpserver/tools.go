package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	toolSendTriageMessage    = "br_send_triage_message"
	toolGetTriageResponse    = "br_get_triage_response"
	toolSendResearchMessage  = "br_send_research_message"
	toolGetResearchResponse  = "br_get_research_response"
	toolSendSpecMessage      = "br_send_spec_message"
	toolGetSpecResponse      = "br_get_spec_response"
	toolSendImplementMessage = "br_send_implement_message"
	toolGetImplementResponse = "br_get_implement_response"
	toolSendReviewMessage    = "br_send_review_message"
	toolGetReviewResponse    = "br_get_review_response"

	toolFindWorkItems    = "br_find_work_items"
	toolGetWorkItem      = "br_get_work_item"
	toolCreateWorkItem   = "br_create_work_item"
	toolCompleteWorkItem = "br_complete_work_item"
)

type empty struct{}
type createdItem struct {
	WorkItemID string `json:"work_item_id"`
}

func registerTools(server *mcp.Server, service Service) {
	for _, tool := range expertTools {
		registerExpertTools(server, service, tool)
	}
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
	addTool(server, &mcp.Tool{Name: toolGetWorkItem, Description: "Read your current conversation's work item and retained expert references. Your item is resolved automatically; no work-item ID is accepted.", InputSchema: toolSchema(toolGetWorkItem)}, func(ctx context.Context, _ empty, a workitems.Attribution) (briquettesapi.WorkItem, error) {
		item, err := service.GetConversationWorkItem(ctx, a)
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
	addTool(server, &mcp.Tool{Name: toolCompleteWorkItem, Description: "Explicitly complete your current conversation's work item with a summary when its goal is satisfied. The item is resolved automatically; no work-item ID is accepted. Returns the full completed work item. Completing an agent task does not complete an item.", InputSchema: toolSchema(toolCompleteWorkItem)}, func(ctx context.Context, r workitems.CompleteRequest, a workitems.Attribution) (briquettesapi.WorkItem, error) {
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

type expertTool struct {
	role                experts.Role
	send, read, purpose string
}

var expertTools = []expertTool{
	{experts.Triage, toolSendTriageMessage, toolGetTriageResponse, "Assess requests and identify uncertainty and useful next steps."},
	{experts.Researcher, toolSendResearchMessage, toolGetResearchResponse, "Answer bounded questions using supplied evidence and identify missing sources."},
	{experts.Spec, toolSendSpecMessage, toolGetSpecResponse, "Clarify requirements and propose specifications from supplied context."},
	{experts.Implement, toolSendImplementMessage, toolGetImplementResponse, "Reason about implementation requests and propose changes from supplied context."},
	{experts.Review, toolSendReviewMessage, toolGetReviewResponse, "Evaluate supplied changes or proposals and report findings."},
}

func registerExpertTools(server *mcp.Server, service Service, tool expertTool) {
	sendDescription := fmt.Sprintf("%s Send a message to %s for your existing open work item. Create the work item first. Only your message is sent; include the context the expert needs. Returns request_id after Briquettes durably queues the request. Omit request_id to start a new task in this expert's conversation. Supply the returned request_id to continue that request's task, including a reply to needs_input. Continuations return the original request_id. Terminal tasks cannot be continued. Briquettes posts a response-ready notice or dispatch error with the same ID. Use %s when a response is ready. If the tool call is interrupted, check the work item for the recorded request before sending again.", tool.purpose, tool.role, tool.read)
	readDescription := fmt.Sprintf("Read the status and available answer for request_id returned by %s. Use this after the response-ready notice or for a manual status check. Status pending means the request is queued or the expert is still working. An optional error explains a Briquettes dispatch failure, including a busy destination. Status dispatch_unconfirmed means the expert may already have started. Status completed includes the expert's free-form response. Reads only the selected response from this expert, starts no work, and does not complete the work item. Interpret the answer before explicitly completing your item.", tool.send)
	addTool(server, &mcp.Tool{Name: tool.send, Description: sendDescription, InputSchema: toolSchema(tool.send)}, func(ctx context.Context, r experts.MessageRequest, a workitems.Attribution) (experts.MessageResponse, error) {
		if err := experts.ValidateMessage(r); err != nil {
			return experts.MessageResponse{}, err
		}
		return service.SendExpertMessage(ctx, tool.role, r, a)
	})
	addTool(server, &mcp.Tool{Name: tool.read, Description: readDescription, InputSchema: toolSchema(tool.read)}, func(ctx context.Context, r experts.ResponseRequest, a workitems.Attribution) (experts.Response, error) {
		if err := experts.ValidateResponse(r); err != nil {
			return experts.Response{}, err
		}
		return service.GetExpertResponse(ctx, tool.role, r, a)
	})
}
