# Work-item and tool contracts

The REST contract lives in [api/openapi.yaml](../api/openapi.yaml). Go wire models, server interfaces/routing, and client are generated into `pkg/briquettesapi`; application types remain independent.

## Submission

`POST /api/work-items` accepts:

```json
{"title":"Research","description":"Summarize this supplied context.","repository":"briquettes-demo"}
```

The title and description must be nonblank; repository must match a configured logical name. Unknown fields are rejected. HTTP 202 returns `{"work_item_id":"<id>"}` once the workflow is accepted. Invalid requests return 400; unavailable coordination returns 503. The frozen repository contains name, URL, and base branch `main`; no issue URL or workflow selection is required.

`GET /api/work-items/{id}` returns HTTP 200 with current application state, 404 when absent/outside retention, or 503 when coordination is unavailable:

```json
{
  "id":"work-1",
  "title":"Research",
  "description":"Summarize this supplied context.",
  "repository":{"name":"briquettes-demo","url":"https://github.com/example-org/project-20.git","base_branch":"main"},
  "status":"completed",
  "delegations":[{
    "id":"work-1-delegation-1",
    "invocation_id":"work-1-invocation-2",
    "agent":"researcher",
    "instructions":"Summarize this supplied context.",
    "status":"completed",
    "result":{"summary":"The researcher report."}
  }],
  "summary":"Research complete."
}
```

Work items are `open` or `completed`; delegations are `outstanding` or `completed`. The same delegation is updated with its result. It remains on the work item for the rest of the run. IDs are application identities, not Temporal or kagent references. Technical failures are not a worker-declared business outcome.

## Agent result contracts

The foreman returns **one decision per turn** through its completed A2A task. To delegate:

```json
{"action":"delegate","agent":"researcher","instructions":"Summarize the supplied context."}
```

To finish:

```json
{"action":"complete","summary":"Research complete."}
```

Briquettes owns these application contracts. It validates the fetched result before interpreting the action. Unknown fields/actions, missing or incompatible fields, blank instructions/summaries, and unavailable agent selections fail coordination. An unstructured answer or an empty completed turn does not imply work-item completion. Briquettes currently uses strict JSON decoding and explicit field/domain checks; application-side JSON Schema validation is deferred.

A `delegate` result creates an outstanding delegation with Briquettes IDs, then a separate activity sends the assignment to the selected agent. That agent returns `{"summary":"..."}`. Briquettes attaches the report to the same delegation and sends the updated item to the existing foreman session. No agent calls back into Briquettes tools; there is no Briquettes MCP endpoint or Temporal tool Update contract.

A `complete` result records the final summary and closes the workflow. The foreman judges whether the goal is met. There are **no** PR, review, quality, or approval gates in this example. It may complete on its first turn without delegating.

## Invocation budget

Each work item may dispatch at most **five agent invocations** in total. The initial foreman turn, every foreman continuation, and each delegated agent invocation count toward the same budget. Agent Card discovery, task fetches, callbacks, duplicate notifications, and tool calls within an agent do not consume it.

The fifth invocation may still return a `complete` result. Attempting to dispatch a sixth fails Temporal coordination with the nonretryable `InvocationLimitExceeded` error before another agent call is sent. The latest public item is retained; hitting the budget does not mark it completed. This bounds orchestration churn, not elapsed waiting time or an agent's own internal loop.

## Agent inputs and report

The initial foreman input includes standing instructions for exactly one JSON decision and `{"work_item": <current item>, "available_agents": [{"name":"researcher","description":"<Agent Card description>"}]}`. Later inputs are just the latest public work item in the same conversation. Card descriptions are fetched once; there is no duplicate agent-description catalog.

This first example runs one invocation at a time. Every foreman turn returns one action. Briquettes waits for the delegated result before starting the next foreman turn. Duplicate or mismatched callback notifications cannot repeat a decision or attach a report to another delegation.

Briquettes accepts the final ordinary A2A text answer containing JSON, or a JSON data part, without requiring kagent output-schema metadata. Text fragments within the final answer artifact are joined; tool and thought parts are excluded. Timeline metadata orders answer artifacts when available, otherwise artifact order is used. A terminal agent message is accepted when no answer artifact exists. The adapter preserves the answer bytes, including malformed JSON, for durable recording before application validation; it does not search earlier answers for a valid result.

Briquettes validates each completed answer against its application-owned JSON Schema, then decodes it and applies field/domain checks. The foreman schema allows exactly one of the delegate and complete shapes; the report schema requires only a string summary. Unknown fields, wrong types, and fields belonging to the other action are rejected. Schemas are compiled once locally; kagent template output schemas and provider-constrained generation are optional. The initial foreman prompt explains both decisions; every delegated assignment includes its report contract.

Request and result bodies are limited to 1 MiB. Report/completion summaries are nonblank and limited to 16 KiB UTF-8 bytes. Provider mappings remain private workflow state and never appear in the public item. Public errors use application codes/messages rather than provider details.
