package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/mcpserver/toolnames"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	toolGetSandbox = "br_get_sandbox"
)

func registerSandboxTools(server *mcp.Server, service Queries, boxes Sandboxes) {
	addWorkItemTool(server, service, &mcp.Tool{Name: toolnames.RequestSandbox, Description: "Request a shared repository sandbox for your open work item. Uses the work item’s retained sandbox template. Returns status preparing, prepared, or error; preparation and repository cloning run in the background and send this conversation a prepared or error message. Wait for readiness before assigning sandbox operations. Repeated requests observe the same preparation, including failure; they do not create replacements.", InputSchema: toolSchema(toolnames.RequestSandbox)}, func(ctx context.Context, _ empty, workItemID workitems.ID) (sandboxes.RequestResponse, error) {
		return boxes.RequestSandbox(ctx, workItemID)
	})
	addTool(server, &mcp.Tool{Name: toolGetSandbox, Description: "Inspect your work item's shared sandbox. Returns status preparing, prepared, or error, with expires_at and error when available. Your foreman or recorded expert conversation resolves it automatically; no sandbox ID is needed. Only a prepared, unexpired sandbox on an open work item accepts file/process operations. All assigned experts share its files and processes. This tool does not create or renew a sandbox.", InputSchema: toolSchema(toolGetSandbox)}, func(ctx context.Context, _ empty, sessionID string) (sandboxes.Snapshot, error) {
		return boxes.GetSandbox(ctx, sessionID)
	})
	registerSandboxTextTool[sandboxexec.ReadRequest](server, boxes, sandboxexec.ReadFile)
	registerSandboxTextTool[sandboxexec.WriteRequest](server, boxes, sandboxexec.WriteFile)
	registerSandboxTextTool[sandboxexec.EditRequest](server, boxes, sandboxexec.EditFile)
	registerSandboxTextTool[sandboxexec.ListRequest](server, boxes, sandboxexec.ListFiles)
	registerSandboxTextTool[sandboxexec.GrepRequest](server, boxes, sandboxexec.GrepFile)
	registerSandboxTextTool[sandboxexec.BashRequest](server, boxes, sandboxexec.Bash)
	registerSandboxTextTool[sandboxexec.ReadCommandRequest](server, boxes, sandboxexec.ReadCommand)
	registerSandboxTextTool[sandboxexec.CommandRequest](server, boxes, sandboxexec.CancelCommand)
}

func registerSandboxTextTool[In any](server *mcp.Server, boxes Sandboxes, operation string) {
	name := sandboxexec.ToolPrefix + operation
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: toolDescription(operation), InputSchema: toolSchema(name)}, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, any, error) {
		ctx, sessionID, err := attributedContext(ctx, name)
		if err != nil {
			return nil, nil, err
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, nil, err
		}
		result, err := boxes.Execute(ctx, operation, raw, sessionID)
		if err != nil {
			return nil, nil, toolError(ctx, err)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: result}}}, nil, nil
	})
}
