package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	toolSendSpecMessage      = "br_send_spec_message"
	toolGetSpecResponse      = "br_get_spec_response"
	toolSendImplementMessage = "br_send_implement_message"
	toolGetImplementResponse = "br_get_implement_response"
	toolSendReviewMessage    = "br_send_review_message"
	toolGetReviewResponse    = "br_get_review_response"
	toolSendPlatformMessage  = "br_send_platform_message"
	toolGetPlatformResponse  = "br_get_platform_response"
	expertMessageSchema      = "send_expert_message"
	expertResponseSchema     = "get_expert_response"

	toolListRepositories = "br_list_repositories"
	toolFindWorkItems    = "br_find_work_items"
	toolGetWorkItem      = "br_get_work_item"
	toolCreateWorkItem   = "br_create_work_item"
	toolCompleteWorkItem = "br_complete_work_item"
)

type empty struct{}
type repositoryCollection struct {
	Repositories []repositories.Repository `json:"repositories"`
}
type createdItem struct {
	WorkItemID string `json:"work_item_id"`
}

func registerTools(server *mcp.Server, service Service) {
	addTool(server, &mcp.Tool{
		Name:        toolListRepositories,
		Description: "Discover repositories configured for work in this Briquettes deployment. Use the returned exact name with br_create_work_item.repository; url identifies the repository. Results are sorted by name and do not perform a live GitHub access or connectivity check. Clone failures retain their existing behavior. No work item or sandbox is required.",
		InputSchema: toolSchema(toolListRepositories),
	}, func(ctx context.Context, _ empty, _ workitems.Attribution) (repositoryCollection, error) {
		items, err := service.ListRepositories(ctx)
		if items == nil {
			items = []repositories.Repository{}
		}
		return repositoryCollection{Repositories: items}, err
	})

	for _, tool := range expertTools {
		registerExpertTools(server, service, tool)
	}
	addTool(server, &mcp.Tool{Name: toolFindWorkItems, Description: "List all retained work items, including completed items and items owned by other conversations. Visibility is eventually consistent; use br_get_work_item to read your conversation's item immediately. Listing does not select an item or transfer ownership.", InputSchema: toolSchema(toolFindWorkItems)}, func(ctx context.Context, _ empty, _ workitems.Attribution) (briquettesapi.WorkItemCollection, error) {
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
	addTool(server, &mcp.Tool{Name: toolGetWorkItem, Description: "Read your current conversation's work item, retained expert references and current sandbox lifecycle (preparing, prepared, deleting, deleted or error). Your item is resolved automatically; no work-item ID is accepted.", InputSchema: toolSchema(toolGetWorkItem)}, func(ctx context.Context, _ empty, a workitems.Attribution) (briquettesapi.WorkItem, error) {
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
	addTool(server, &mcp.Tool{Name: toolCompleteWorkItem, Description: "Explicitly complete your current conversation's work item when its goal is satisfied. Returns the full completed item while the sandbox may still be deleting. Closure drains preparation and deletes the owned sandbox, including its files and running processes, with a two-minute deletion retry budget. Failure retains completion and records sandbox status error with an explanation; missing identity is left to expiry without another creation request. Repeating the same summary returns recorded state; a different summary fails. Completion prevents further expert messages and sandbox file/process operations for this item. Completing an expert request does not complete the item. Further tracked work requires a new foreman conversation.", InputSchema: toolSchema(toolCompleteWorkItem)}, func(ctx context.Context, r workitems.CompleteRequest, a workitems.Attribution) (briquettesapi.WorkItem, error) {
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
	{experts.Spec, toolSendSpecMessage, toolGetSpecResponse, "Investigate requirements and develop a specification, including repository inspection or document authoring in a prepared sandbox."},
	{experts.Implement, toolSendImplementMessage, toolGetImplementResponse, "Make and verify requested repository changes in a prepared sandbox."},
	{experts.Review, toolSendReviewMessage, toolGetReviewResponse, "Independently inspect changes or proposals and report findings, using a prepared sandbox when needed."},
	{
		role: experts.Platform, send: toolSendPlatformMessage, read: toolGetPlatformResponse,
		purpose: "Investigate infrastructure and observability questions. Include the relevant environment, symptoms, time range, and known evidence in the message.",
	},
}

func registerExpertTools(server *mcp.Server, service Service, tool expertTool) {
	sendDescription := fmt.Sprintf("%s Message %s for your existing open work item; create the item first. Each expert retains its own conversation across requests. Returns a Briquettes-owned task_id after durably queuing the message, without waiting for the expert's answer. Continuing a task returns its original task_id. Briquettes posts a response-ready notice or dispatch error with the same ID; use %s to read the outcome. If the tool call is interrupted, check br_get_work_item for the recorded request before sending again.", tool.purpose, tool.role, tool.read)
	readDescription := fmt.Sprintf("Read the status and available free-form response for task_id returned by %s. Use after the matching response-ready notice. An explicit user request for current status permits a single read, not a polling loop. Status pending means queued or working: wait for the notice rather than repeatedly reading. Status completed means an answer is available; failed means dispatch or execution failed; canceled and rejected mean the request stopped without completion. Status dispatch_unconfirmed means the expert may already have started: do not blindly resend. Status needs_input or needs_authentication means the expert requires input or authentication; inspect response and continue that request with the matching send tool when ready. Optional error describes Briquettes dispatch failure, independently of expert response content. Reads start no work and do not complete the work item.", tool.send)
	addTool(server, &mcp.Tool{Name: tool.send, Description: sendDescription, InputSchema: toolSchema(expertMessageSchema)}, func(ctx context.Context, r experts.MessageRequest, a workitems.Attribution) (experts.MessageResponse, error) {
		if err := experts.ValidateMessage(r); err != nil {
			return experts.MessageResponse{}, err
		}
		return service.SendExpertMessage(ctx, tool.role, r, a)
	})
	addTool(server, &mcp.Tool{Name: tool.read, Description: readDescription, InputSchema: toolSchema(expertResponseSchema)}, func(ctx context.Context, r experts.ResponseRequest, a workitems.Attribution) (experts.Response, error) {
		if err := experts.ValidateResponse(r); err != nil {
			return experts.Response{}, err
		}
		return service.GetExpertResponse(ctx, tool.role, r, a)
	})
}
