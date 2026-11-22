package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	toolRequestSandbox     = "br_request_sandbox"
	toolGetSandbox         = "br_get_sandbox"
	toolReadFile           = "br_read_sandbox_file"
	toolWriteFile          = "br_write_sandbox_file"
	toolStartProcess       = "br_start_sandbox_process"
	toolGetProcess         = "br_get_sandbox_process"
	toolReadProcessOutputs = "br_read_sandbox_outputs"
	toolKillProcess        = "br_kill_sandbox_process"
)

func registerSandboxTools(server *mcp.Server, service Service, boxes *sandboxes.Service) {
	addTool(server, &mcp.Tool{Name: toolRequestSandbox, Description: "Request a sandbox for your current work item when repository work is needed. Uses its configured template and repository. Returns promptly; preparation runs in the background and sends this conversation a ready or failed message. Repeated requests observe the same preparation, including failure; they do not create replacements.", InputSchema: toolSchema(toolRequestSandbox)}, func(ctx context.Context, _ empty, a workitems.Attribution) (sandboxes.RequestResponse, error) {
		return service.RequestSandbox(ctx, a)
	})
	addTool(server, &mcp.Tool{Name: toolGetSandbox, Description: "Inspect your work item's shared sandbox preparation status and expiration. Your owning foreman or recorded expert conversation resolves it automatically.", InputSchema: toolSchema(toolGetSandbox)}, func(ctx context.Context, _ empty, a workitems.Attribution) (sandboxes.Snapshot, error) {
		return boxes.GetSandbox(ctx, a)
	})
	addTool(server, &mcp.Tool{Name: toolReadFile, Description: "Read a text file in the shared sandbox as numbered lines. Relative paths start at the repository checkout. Use next_offset to continue. Binary and image reads are unsupported.", InputSchema: toolSchema(toolReadFile)}, boxes.ReadFile)
	addTool(server, &mcp.Tool{Name: toolWriteFile, Description: "Replace a shared sandbox file with base64 content, up to 1 MiB decoded. Relative paths start at the repository checkout. A failed write may leave partial content.", InputSchema: toolSchema(toolWriteFile)}, boxes.WriteFile)
	addTool(server, &mcp.Tool{Name: toolStartProcess, Description: "Start one command in the shared sandbox using an executable and argument array. Use bash -c explicitly for shell syntax. Defaults to the repository directory. Returns process_id immediately; use br_get_sandbox_process and br_read_sandbox_outputs. An uncertain response may mean the command started; do not blindly repeat it.", InputSchema: toolSchema(toolStartProcess)}, boxes.StartProcess)
	addTool(server, &mcp.Tool{Name: toolGetProcess, Description: "Inspect a process in your shared sandbox. exit_code is present only once it exits. Handles are lost when the guest restarts.", InputSchema: toolSchema(toolGetProcess)}, boxes.GetProcess)
	addTool(server, &mcp.Tool{Name: toolReadProcessOutputs, Description: "Read currently available stdout/stderr as base64, up to 1 MiB combined. Pass the returned byte offsets to continue. This does not wait for completion.", InputSchema: toolSchema(toolReadProcessOutputs)}, boxes.ReadOutputs)
	addTool(server, &mcp.Tool{Name: toolKillProcess, Description: "Send a kill request to a process in the shared sandbox. Use br_get_sandbox_process to observe exit.", InputSchema: toolSchema(toolKillProcess)}, boxes.KillProcess)
}
