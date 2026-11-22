# Native A2A continuation

Approved in conversation, including the subsequent naming decision.

Use `request_id` as the single public request handle, replacing `response_id` in send results and response lookups. Add optional `request_id` to existing expert-specific send tools. Without it, queue a new request; with it, continue the selected request's stored A2A task and conversation. Keep the original handle for continuation; message IDs remain distinct per send.

Validate ownership and expert identity and consult current native task state before continuation. Never reopen terminal tasks. Preserve native state distinctions and select action-required content from the current status message rather than an older artifact. Expert content remains free-form.

Preserve asynchronous notifications for multiple INPUT_REQUIRED events followed by completion. Each distinct event needs a distinct notice identity; transport retries of the same event must not suppress subsequent events or multiply delivery unnecessarily. Preserve webhook routing to the original request.

The chosen approach is explicit request targeting through existing tools. Conversation-only routing cannot identify a task. Automatic targeting of the latest task is ambiguous when an expert has multiple requests.

No assignment system, result schemas, automatic answers or approvals, agent-role changes, prompt rewrites, compatibility aliases, or database migration scaffolding. Update existing owning guides and tests. Tool descriptions may change to explain their contract; embedded agent prompts remain untouched.
