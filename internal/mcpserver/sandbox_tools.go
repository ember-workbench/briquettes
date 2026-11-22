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
	addTool(server, &mcp.Tool{Name: toolRequestSandbox, Description: "Request a shared repository sandbox for your open work item. Requires a configured sandbox template. Returns status preparing, ready, or failed; preparation and repository cloning run in the background and send this conversation a ready or failed message. Wait for readiness before assigning sandbox operations. Repeated requests observe the same preparation, including failure; they do not create replacements.", InputSchema: toolSchema(toolRequestSandbox)}, func(ctx context.Context, _ empty, a workitems.Attribution) (sandboxes.RequestResponse, error) {
		return service.RequestSandbox(ctx, a)
	})
	addTool(server, &mcp.Tool{Name: toolGetSandbox, Description: "Inspect your work item's shared sandbox. Returns status preparing, ready, failed, or expired, with expires_at and error when available. Your foreman or recorded expert conversation resolves it automatically; no sandbox ID is needed. Only a ready, unexpired sandbox on an open work item accepts file/process operations. All assigned experts share its files and processes. This tool does not create or renew a sandbox.", InputSchema: toolSchema(toolGetSandbox)}, func(ctx context.Context, _ empty, a workitems.Attribution) (sandboxes.Snapshot, error) {
		return boxes.GetSandbox(ctx, a)
	})
	addTool(server, &mcp.Tool{Name: toolReadFile, Description: "Read a shared sandbox text file as numbered lines, up to 2,000 lines or 32 KiB per page. Lines longer than 2,000 bytes are cut and marked. Pass next_offset as offset to continue; its absence means the end of the file. Binary and image reads are unsupported.", InputSchema: toolSchema(toolReadFile)}, boxes.ReadFile)
	addTool(server, &mcp.Tool{Name: toolWriteFile, Description: "Replace a shared sandbox file with base64 content, up to 1 MiB decoded. This replaces the whole file rather than applying a patch. A failed write may leave partial content; inspect the file before deciding how to recover.", InputSchema: toolSchema(toolWriteFile)}, boxes.WriteFile)
	addTool(server, &mcp.Tool{Name: toolStartProcess, Description: "Start one command in the shared sandbox. Returns process_id and state promptly; a successful start does not establish command success. Use br_get_sandbox_process for exit status and br_read_sandbox_outputs for output, including after exit. An uncertain response may mean the command started; do not blindly repeat it.", InputSchema: toolSchema(toolStartProcess)}, boxes.StartProcess)
	addTool(server, &mcp.Tool{Name: toolGetProcess, Description: "Inspect a process in your shared sandbox. Returns state running or exited; exit_code is present only once it exits. This does not wait for exit or read output.", InputSchema: toolSchema(toolGetProcess)}, boxes.GetProcess)
	addTool(server, &mcp.Tool{Name: toolReadProcessOutputs, Description: "Read currently available stdout/stderr as base64, up to 1 MiB combined. Returned stdout_offset and stderr_offset are the next byte positions. If truncated is true, continue from those offsets to read the remaining page data. An empty page or truncated=false does not establish process completion; use br_get_sandbox_process for exit status. This does not wait for completion.", InputSchema: toolSchema(toolReadProcessOutputs)}, boxes.ReadOutputs)
	addTool(server, &mcp.Tool{Name: toolKillProcess, Description: "Send a kill request to a process in the shared sandbox. Use br_get_sandbox_process to observe exit.", InputSchema: toolSchema(toolKillProcess)}, boxes.KillProcess)
}
