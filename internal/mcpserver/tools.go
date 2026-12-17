package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	toolListExperts       = "br_list_experts"
	toolSendExpertMessage = "br_send_expert_message"
	toolGetExpertResponse = "br_get_expert_response"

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
type expertCollection struct {
	Experts []experts.Expert `json:"experts"`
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

	registerExpertTools(server, service)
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

func registerExpertTools(server *mcp.Server, service Service) {
	addTool(server, &mcp.Tool{
		Name:        toolListExperts,
		Description: toolDescription(toolListExperts),
		InputSchema: toolSchema(toolListExperts),
	}, func(ctx context.Context, _ empty, _ workitems.Attribution) (expertCollection, error) {
		items, err := service.ListExperts(ctx)
		if items == nil {
			items = []experts.Expert{}
		}
		return expertCollection{Experts: items}, err
	})
	addTool(server, &mcp.Tool{
		Name:        toolSendExpertMessage,
		Description: toolDescription(toolSendExpertMessage),
		InputSchema: toolSchema(toolSendExpertMessage),
	}, func(ctx context.Context, r experts.MessageRequest, a workitems.Attribution) (experts.MessageResponse, error) {
		if err := experts.ValidateMessage(r); err != nil {
			return experts.MessageResponse{}, err
		}
		return service.SendExpertMessage(ctx, r, a)
	})
	addTool(server, &mcp.Tool{
		Name:        toolGetExpertResponse,
		Description: toolDescription(toolGetExpertResponse),
		InputSchema: toolSchema(toolGetExpertResponse),
	}, func(ctx context.Context, r experts.ResponseRequest, a workitems.Attribution) (experts.Response, error) {
		if err := experts.ValidateResponse(r); err != nil {
			return experts.Response{}, err
		}
		return service.GetExpertResponse(ctx, r, a)
	})
}
