// Package toolnames defines Briquettes MCP tool names shared by registration and validation.
package toolnames

const (
	// ListExperts discovers retained delegation targets.
	ListExperts = "br_list_experts"
	// SendExpertMessage delegates work to an assigned Expert.
	SendExpertMessage = "br_send_expert_message"
	// GetExpertResponse reads a delegation response.
	GetExpertResponse = "br_get_expert_response"
	// GetWorkItem reads the caller's assigned work item.
	GetWorkItem = "br_get_work_item"
	// CompleteWorkItem closes a work item.
	CompleteWorkItem = "br_complete_work_item"
	// RequestSandbox requests preparation of the shared sandbox.
	RequestSandbox = "br_request_sandbox"
)
