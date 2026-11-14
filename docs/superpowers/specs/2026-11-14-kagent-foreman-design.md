# Foreman-led Briquettes: first backend example

Status: approved, with one structured foreman decision per turn.

## Purpose

Submit one work item, invoke a foreman, let it delegate supplied-text research,
attach the report, and return the updated item to the same foreman session.
The foreman completes the item by returning a structured `complete` result.

Temporal executes and records the decisions. kagent owns agent execution,
sessions, models, tools, and transcripts. Briquettes owns result validation.
Briquettes has no workflow YAML, frontend, local harnesses, workspace transfers,
application database, or MCP command channel.

## Agreed scope

- One configured repository per item, resolved and frozen with base branch `main`.
- No issue URL or Git work is required for the supplied-text example.
- One new foreman session per work item, continued for later turns.
- Exactly one action per foreman turn and one active invocation at a time.
- The allowed agent set initially contains one logical `researcher`.
- Results for both agents arrive through the same webhook/fetch mechanism.
- Five agent invocations maximum, including the initial and later foreman turns.
- No PR/approval/readiness gates, automatic technical recovery, parallel work,
  follow-ups, attachments, or document integrations in this cut.
- Agent manifests belong in the homelab repository, in `briquettes`.
- Authentication and issuer validation remain deferred for this trusted example.

## Responsibilities and deployment

One Go application serves REST/callbacks and runs the Temporal worker. Multiple
replicas can share its task queue. HTTP handlers translate requests into workflow
starts, queries, and Signals; agent network calls run as activities.

```mermaid
flowchart LR
    U[API caller] --> R[Briquettes REST and callbacks]
    R --> T[Temporal workflow]
    T --> A[Briquettes activities]
    A --> K[kagent gateway]
    K --> F[Foreman session]
    K --> W[Researcher session]
    K -->|Completion notification| R
```

Deploy Briquettes behind an internal Service or ingress. `KAGENT_URL` identifies the
kagent gateway; `BRIQUETTES_CALLBACK_URL` is the agent-reachable Briquettes base URL.
Temporal connection settings are independent. There is no Briquettes MCP binding.
The homelab configures both agents to emit the application result shapes and
allows the chosen callback destination in kagent's push policy.

## Work-item contract and ownership of state

Submission contains `title`, `description`, and logical `repository`. Briquettes
allocates its work-item ID and freezes the repository URL and base branch.
The public item contains status, delegations/results, and an optional final
summary. Each delegation has its own ID and agent invocation ID.

### Public work item versus private workflow state

```mermaid
flowchart TB
    T[Workflow state] --> P[Public work item]
    T --> X[Private execution state]
    P --> D[Delegation IDs and reports]
    P --> S[Status and final summary]
    X --> F[Foreman conversation reference]
    X --> I[Current invocation and task reference]
    X --> B[Invocation budget]
    P --> Q[REST query and foreman input]
```

Only application identities appear in the public item and foreman input.
kagent task/session references, configured target references, and Temporal
identities remain private. No second database or projection is maintained.
Temporal history reconstructs workflow state from inputs, Signals, activity
results, and commands. Queries return current state or completed state within
Temporal retention; expired history has no application-store fallback.

## Result contracts and asynchronous flow

Briquettes owns these application result contracts. The foreman returns either:

```json
{"action":"delegate","agent":"researcher","instructions":"Summarize the supplied context."}
```

or:

```json
{"action":"complete","summary":"Research complete."}
```

The researcher returns:

```json
{"summary":"The researcher report."}
```

Briquettes validates ordinary final A2A answers with application-owned JSON Schemas,
then strict JSON decoding and explicit field/domain checks. The adapter extracts
answer bytes without foreman/researcher result types or a role-specific schema
selector. The workflow chooses the application decoder based on its current
invocation's purpose and validates the selected agent against its captured
allowed set.

No kagent output schema or schema metadata is required. Final text containing
JSON and JSON data parts are supported; tool and thought parts are excluded.
Briquettes supplies the decision contract in the initial foreman prompt and the
report contract in each delegated assignment. Later foreman turns continue the
same conversation with the updated work item.

## Work-item lifecycle

```mermaid
stateDiagram-v2
    [*] --> Open
    Open --> Open: Delegate result and researcher report
    Open --> Completed: Complete result with summary
    Completed --> [*]
    note right of Open
        Invalid results or an exhausted budget stop coordination.
        They do not infer application completion.
    end note
```

A completed foreman turn alone does not complete the work item. Briquettes must
fetch and validate its action. Completion may happen on the initial turn; no
research, PR, review, or approval prerequisite is imposed.

## Assignment lifecycle

```mermaid
stateDiagram-v2
    [*] --> Outstanding: Valid delegate result
    Outstanding --> Completed: Valid researcher report
    Completed --> [*]
```

Briquettes creates the delegation before its send activity. A completed researcher
report updates that same delegation; it does not append a replacement record.
The report remains attached on later foreman turns.

## Successful end-to-end sequence

```mermaid
sequenceDiagram
    participant U as API caller
    participant R as Briquettes HTTP
    participant T as Temporal workflow and activities
    participant K as kagent
    participant F as Foreman session
    participant A as Researcher session
    U->>R: POST work item
    R->>T: Start with frozen item and target configuration
    T-->>R: Workflow accepted
    R-->>U: Work-item ID
    T->>K: Fetch configured Agent Cards once
    T->>K: Send initial foreman input with callback
    K->>F: Work item and available agents
    F-->>K: Structured delegate result
    K->>R: Foreman completion webhook
    R->>T: Signal invocation notification
    T->>K: Fetch foreman task and structured result
    K-->>T: Completed task with decision
    Note over T: Fetch result is durable before applying the decision
    T->>T: Validate selection and create outstanding delegation
    T->>K: Separate activity sends researcher assignment
    K->>A: Assignment instructions
    A-->>K: Structured summary
    K->>R: Researcher completion webhook
    R->>T: Signal invocation notification
    T->>K: Fetch researcher task and result
    K-->>T: Completed task with report
    T->>T: Validate and attach report to delegation
    T->>K: Separate activity continues foreman session
    K->>F: Updated public work item
    F-->>K: Structured complete result
    K->>R: Foreman completion webhook
    R->>T: Signal invocation notification
    T->>K: Fetch foreman task and result
    K-->>T: Completed task with final decision
    T->>T: Validate and record final summary
    U->>R: GET work item
    R->>T: Query current or completed state
    T-->>R: Public work item
    R-->>U: Work item with reports and final summary
```

## Foreman delivery and invocation budget

The initial foreman input contains the public work item and the allowed logical
agent names/descriptions fetched from Agent Cards. Subsequent turns receive only
the latest public item. Briquettes exclusively orchestrates that conversation.

```mermaid
stateDiagram-v2
    [*] --> ForemanRunning
    ForemanRunning --> ForemanResult: Completion notification and task fetch
    ForemanResult --> ResearcherRunning: Delegate decision
    ResearcherRunning --> ResearcherResult: Completion notification and task fetch
    ResearcherResult --> ForemanRunning: Attach report and send updated item
    ForemanResult --> Completed: Complete decision
    Completed --> [*]
```

No tool acknowledgement, busy-turn delivery queue, or parallel-assignment
coalescing is needed. An old/duplicate notification is ignored when it does not
identify the current invocation. A notification with mismatched task/context
references cannot apply a result. A valid notification received before Send
returns stays buffered in Temporal until the task reference is known.

```mermaid
stateDiagram-v2
    [*] --> Call1
    Call1 --> Call2: Foreman delegates
    Call2 --> Call3: Researcher report
    Call3 --> Call4: Foreman delegates
    Call4 --> Call5: Researcher report
    Call1 --> Completed: Foreman completes
    Call3 --> Completed: Foreman completes
    Call5 --> Completed: Foreman completes
    Call5 --> LimitExceeded: Foreman asks for another invocation
    Completed --> [*]
    LimitExceeded --> [*]
```

The private counter is reconstructed by replay. Before a sixth Send, the workflow
fails with nonretryable `InvocationLimitExceeded`. It does not reset after a
worker restart. Callback/task-fetch traffic and agent-internal tool calls do not
count. The cap bounds orchestration churn, not elapsed waiting time.

## Durability boundaries

Allocate application invocation identity before sending. A2A immediate-return
Send yields a task/context reference retained privately. The callback is a hint;
fetch the authoritative task before interpreting its result. A completed fetch
activity is recorded before the workflow applies its result and schedules the
next send activity. Replaying that history reconstructs the same state and IDs.

The send activity has one attempt. Temporal does not make external sends exactly
once: an uncertain send surfaces as failure rather than being blindly repeated.
Missing callbacks may leave coordination waiting. Automated reconciliation,
technical-failure investigation, and recovery commands remain deferred.

## Testing and CI

Default tests use real workflow/activity logic in Temporal's in-process suite,
with the remote-agent boundary substituted and waits time-skipped. Local wire
tests use the official kagent client and upstream A2A server. REST tests exercise
the generated contract and callback translation. One opt-in real Temporal smoke
uses fake agents to exercise webhook-driven delegation and completion.

CI checks formatting, generation, vet, ordinary/race tests, and the Go build.
On main only, successful checks are followed by a versioned Git tag and the
single Briquettes image published to GHCR. PRs verify code without building or
publishing container images. No deployment or model-backed test runs automatically.
Agent manifests stay in homelab.

## Replacement scope

Remove the superseded MCP handlers, tool Update contracts, and role-specific
adapter decoding. Keep HTTP thin, application contracts in work-item code,
provider protocol adaptation in kagent, and orchestration in Temporal.
No generic scheduler, schema registry, external state store, or polling subsystem
is introduced. Refer to the existing owning guides for setup and operations.
