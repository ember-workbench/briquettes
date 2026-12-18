package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	toolListExperts       = "br_list_experts"
	toolSendExpertMessage = "br_send_expert_message"
	toolGetExpertResponse = "br_get_expert_response"

	toolListRepositories = "br_list_repositories"
	toolFindWorkItems    = "br_find_work_items"
	toolGetWorkItem      = "br_get_work_item"
	toolCompleteWorkItem = "br_complete_work_item"
)

type empty struct{}
type workItemCollection struct {
	Items []workitems.Detail `json:"items"`
}
type repositoryCollection struct {
	Repositories []config.RepositoryOption `json:"repositories"`
}
type expertCollection struct {
	Experts []workitems.Expert `json:"experts"`
}

func registerCatalog(server *mcp.Server, catalog Catalog) {
	addTool(server, &mcp.Tool{
		Name:        toolListRepositories,
		Description: "Discover repositories configured for work in this Briquettes deployment. The exact name identifies a configured repository; url is its remote. Results are sorted by name and do not perform a live GitHub access or connectivity check. Clone failures retain their existing behavior. No sandbox is required.",
		InputSchema: toolSchema(toolListRepositories),
	}, func(ctx context.Context, _ empty, _ string) (repositoryCollection, error) {
		items := catalog.ListRepositories()
		if items == nil {
			items = []config.RepositoryOption{}
		}
		return repositoryCollection{Repositories: items}, nil
	})

}

type completeRequest struct {
	Summary string `json:"summary"`
}

type messageResponse struct {
	DelegationID delegations.ID `json:"delegation_id"`
}

func registerTools(server *mcp.Server, service Queries, commands Commands) {
	addTool(server, &mcp.Tool{Name: toolFindWorkItems, Description: "List all retained work items, including completed items and items owned by other conversations. Use br_get_work_item to read your conversation's item. Listing does not select an item or transfer ownership.", InputSchema: toolSchema(toolFindWorkItems)}, func(ctx context.Context, _ empty, _ string) (workItemCollection, error) {
		items, err := service.FindWorkItems(ctx)
		if items == nil {
			items = []workitems.Detail{}
		}
		return workItemCollection{Items: items}, err
	})
	addWorkItemTool(server, service, &mcp.Tool{Name: toolGetWorkItem, Description: "Read your current conversation's work item, retained expert references and current sandbox lifecycle (preparing, prepared, deleting, deleted or error). Your item is resolved automatically; no work-item ID is accepted.", InputSchema: toolSchema(toolGetWorkItem)}, func(ctx context.Context, _ empty, workItemID workitems.ID) (workitems.Detail, error) {
		return service.GetWorkItem(ctx, workItemID)
	})
	addWorkItemTool(server, service, &mcp.Tool{Name: toolCompleteWorkItem, Description: "Explicitly complete your current conversation's work item when its goal is satisfied. Returns the full completed item while the sandbox may still be deleting. Closure drains preparation and deletes the owned sandbox, including its files and running processes, with a two-minute deletion retry budget. Failure retains completion and records sandbox status error with an explanation; missing identity is left to expiry without another creation request. Repeating the same summary returns recorded state; a different summary fails. Completion prevents further expert messages and sandbox file/process operations for this item. Completing an expert request does not complete the item. Further tracked work requires a new work item.", InputSchema: toolSchema(toolCompleteWorkItem)}, func(ctx context.Context, r completeRequest, workItemID workitems.ID) (workitems.Detail, error) {
		if err := workitems.ValidateSummary(r.Summary); err != nil {
			return workitems.Detail{}, err
		}
		if err := commands.CompleteWorkItem(ctx, workItemID, workitems.CompleteRequest{Summary: r.Summary}); err != nil {
			return workitems.Detail{}, err
		}
		return service.GetWorkItem(ctx, workItemID)
	})
}

func registerExpertTools(server *mcp.Server, service Queries, delegates Experts) {
	addWorkItemTool(server, service, &mcp.Tool{
		Name:        toolListExperts,
		Description: toolDescription(toolListExperts),
		InputSchema: toolSchema(toolListExperts),
	}, func(ctx context.Context, _ empty, workItemID workitems.ID) (expertCollection, error) {
		items, err := service.ListExperts(ctx, workItemID)
		if items == nil {
			items = []workitems.Expert{}
		}
		return expertCollection{Experts: items}, err
	})
	addWorkItemTool(server, service, &mcp.Tool{
		Name:        toolSendExpertMessage,
		Description: toolDescription(toolSendExpertMessage),
		InputSchema: toolSchema(toolSendExpertMessage),
	}, func(ctx context.Context, r delegations.MessageRequest, workItemID workitems.ID) (messageResponse, error) {
		if err := delegations.ValidateMessage(r); err != nil {
			return messageResponse{}, err
		}
		id, err := delegates.SendExpertMessage(ctx, workItemID, r)
		return messageResponse{DelegationID: id}, err
	})
	addWorkItemTool(server, service, &mcp.Tool{
		Name:        toolGetExpertResponse,
		Description: toolDescription(toolGetExpertResponse),
		InputSchema: toolSchema(toolGetExpertResponse),
	}, func(ctx context.Context, r delegations.ResponseRequest, workItemID workitems.ID) (delegations.Response, error) {
		if err := delegations.ValidateResponse(r); err != nil {
			return delegations.Response{}, err
		}
		return delegates.GetExpertResponse(ctx, workItemID, r)
	})
}
