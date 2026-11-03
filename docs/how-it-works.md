# How Briquettes works

Briquettes turns a submitted task into a sequence of agent, Git, and GitHub steps.
The API accepts work, Temporal coordinates execution, and workers perform the
steps. The dashboard and CLI use the same API to submit tasks and follow results.

## Processes and ownership

```mermaid
flowchart LR
  Client[Dashboard / CLI / A2A] --> API
  API --> Database[(PostgreSQL)]
  API --> Temporal
  Temporal --> Orchestrator
  Orchestrator -->|schedule steps| Temporal
  Temporal --> Workers
  Workers -->|output and reports| API
  Temporal --> Manager[Workspace manager]
  Manager <-->|SSH / rsync| Files[Worker files]
  Workers --> Files
```

| Process | Responsibility |
| --- | --- |
| API | Validate submissions, persist execution state, collect output, and serve the dashboard |
| Orchestrator | Interpret workflow steps and routes through Temporal |
| Step workers | Run agents, Git operations, PR creation, and CI inspection |
| Workspace manager | Save and restore execution files between worker assignments |
| Transfer helpers | Expose each worker's files to the manager through restricted SSH/rsync |

Briquettes uses external model services, GitHub, and optional MCP servers.
Temporal provides durable workflow execution and task delivery. Only the API
and explicit maintenance commands access the application database; Temporal
has separate persistence.


## From task to result

A **workflow** defines inputs, steps, and routes. A **plan** records submitted
intent. An **execution** runs a frozen copy of the resolved workflow and inputs.
The API validates and saves the plan and execution before starting Temporal.
Configuration changes affect new submissions.

The shipped [software-change workflow](../config/workflow-templates/software-change.yaml)
follows this path:

```text
prepare → implement → commit → push → PR → CI → review → approved
              ↑                           │       │
              └──────── feedback ──────────┴───────┘
```

Agent steps leave changes uncommitted. Publication and CI are explicit steps;
CI checks the exact candidate commit. Failed CI or review feedback starts
another implementation visit. Exhausted retries or visit limits fail the
execution. Approval does not merge the PR.

Named **harnesses** hold native settings and MCP tools. Named **agents** select a
harness, provider, model, and reusable instructions. Steps choose an agent and
workspace; deployment supplies credentials and runtime resources. See the
[workflow reference](workflow-contract.md) for fields and binding rules.

## Retry and workspace lifecycle

Steps sharing a named workspace share files. Agent conversations remain scoped
to each configured step, even when steps share an agent or directory.

A workspace step reserves a worker through a Temporal session. The manager
restores saved files, the worker runs the activity, then the manager saves the
result before cleaning the worker. A later step can use another replica.

| Mechanism | What happens |
| --- | --- |
| Activity retry | Repeats the failed activity using current working files |
| Worker loss | Restores the latest complete save; unsaved work can be lost |
| Transfer retry | Retries restore/save/cleanup without repeating completed business work |
| Pending CI | Waits, then inspects the same candidate again |
| Feedback route | Starts another step visit with prior outputs and saved files |

The latest complete save remains after success, failure, or cancellation.
See [storage and recovery](operations/storage-and-recovery.md) for operator actions.

## Events and presentation

Workers retain agent output in an outbox and publish it to the API. The API
combines that output with Temporal observations into persisted execution state.
The dashboard receives state and output over SSE. Observation reports progress;
it does not decide workflow outcomes. See [execution state and output](events.md)
for the dashboard and integration contract.
