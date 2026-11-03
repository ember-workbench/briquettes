# Workflow and API contract

This reference describes the current implementation with `schema_version: 1`.
Use the [software-change
example](../config/workflow-templates/software-change.yaml) for a complete
coding workflow and [How briquettes works](how-it-works.md) for execution
and recovery overview. For local checks and CI, see [development](development.md).

Use this reference by topic:
[submission](#submission-and-configuration-loading) ·
[API client](#rest-api-and-go-client) ·
[deployment files](#deployment-files) ·
[agents](#agent-execution-settings) ·
[workflow YAML](#workflow-yaml-and-inputs) ·
[routing and retries](#steps-routes-retries-and-polling) ·
[bindings](#input-bindings) ·
[step types](#supported-step-types) ·
[workspaces](#workers-workspaces-and-instructions) ·
[GitHub](#github-prs-and-ci) · [limits](#results-and-limits).

## Workspace selection and agent conversations

Workflows declare named `workspaces`, each selecting a factory worker. A step
selects its directory through `workspace`; its worker is inherited from that
declaration. An explicitly supplied worker must match. Workers define queues,
supported operations and a storage `workspace_group`. Reusable harness and agent
definitions supply agent execution settings.

```yaml
workspaces:
  working: {worker: development}
  verification: {worker: development}
```

Steps using the same workspace share its files across visits. Different names
select different directories, scoped to the execution and storage group. Local
workspace references require the same configured worker; the manager transfers
its saved execution state between physical replicas.

Agent steps accept `conversation: fresh` (the default) or `conversation:
resume`. Conversation selection is independent of directory selection: sharing a
checkout does not share the agent histories of different configured steps.
Existing step-level model, reasoning-effort, MCP tool and instruction settings
remain available. Non-agent step types reject conversation settings.

## Submission and configuration loading

HTTP submissions contain configured repository ID `repository`, repository-local
`workflow`, `inputs`, and optional `execution_id`. The API generates an
execution ID when omitted. REST submission is public for now; event ingestion,
cancellation, artifact publication, and A2A keep their service-token
authentication.

The API loads `FACTORY_CONFIG` (default `config/factory.yaml`) and
`WORKFLOW_TEMPLATE_DIR` (default `config/workflow-templates`) at startup. Main
configuration contains `schema_version`, `repositories`, and `workers`, plus
optional `model_providers`, `mcp_servers`, `harnesses` and `agents`. Each
repository has `url`, `base_branch`, and a `workflows` map. Its workflow values
contain `template` and optional `instructions` keyed by agent step ID:

```yaml
workflows:
  maintenance:
    template: software-change
    instructions:
      implement: |
        Make a focused maintenance change.
  new-feature:
    template: software-change
```

Template filenames supply template IDs. The API rejects unknown
template/step/worker references, instruction replacements for non-agent steps,
and invalid definitions at startup. It replaces configured instructions on a
detached template copy; omitted replacements keep template defaults. Repository
workflow IDs are local to the repository, so two uses can share a template
without sharing instructions.

Repository URL and base branch are injected into declared workflow inputs from
configuration; submitting either as an input is rejected. A2A uses
`metadata.factory.repository`, `metadata.factory.workflow`, and
`metadata.factory.inputs`. Message text never supplies an implicit task.

Files use strict YAML and the existing 256 KiB individual file limit. The API
freezes effective instructions, input values, repository/workflow/template
identity, worker metadata, configuration provenance, and a snapshot digest. It
saves the supplied inputs in a plan and the resolved snapshot in an execution
atomically in PostgreSQL before starting Temporal with that snapshot.
`accepted_snapshot` remains internal; browser execution responses do not expose
the frozen configuration. Target repository changes do not alter configuration.
Configuration snapshots do not change the existing Git checkout/candidate
semantics.

A duplicate saved execution ID reuses its original plan and frozen snapshot
instead of replacing its inputs. An uncertain start returns the saved execution
and plan identities for explicit same-ID retry. Saved-but-not-started work is not dispatched automatically on API
restart. An ID retained by Temporal for a different plan returns 409. Catalog
reads come from configuration, including repositories with zero executions; the
database stores plans, executions, and events. Plan editing is future work.

Sources: [submission](../internal/api/services/executions/submission.go),
[catalog loading](../internal/workflows/catalog/catalog_load.go), and
[configuration resolution](../internal/workflows/catalog/catalog_resolve.go).

## REST API and Go client

Edit the [OpenAPI contract](../api/openapi.yaml) before changing REST behavior.
Keep it compatible with OpenAPI 3.0 consumers, including Agentgateway's
OpenAPI-to-MCP adapter. Nullable fields use a scalar `type` and `nullable: true`
rather than a type array containing `null`.
Regenerate the checked-in Go types, strict server interfaces/routing, embedded
specification, and public client with the pinned tool using Go 1.27.1, matching
`go.mod`, CI and the container builds:

```sh
go generate ./api
go generate ./internal/briquettescli
```

The CLI reuses the embedded contract for API query flags, validation and help;
its man page is generated from the same help. Workflow input declarations are
discovered from the live repository workflow endpoint. See the [CLI guide](../README.md#cli).

Generated code lives in `pkg/factoryapi/api.gen.go`; do not edit it directly. CI
validates the contract and rejects uncommitted generation drift. HTTP handlers
use `net/http` and validate requests against the embedded contract. A2A routing and
messages remain owned by the A2A SDK.

Go callers can import `github.com/ember-workbench/briquettes/pkg/factoryapi`:

```go
token := os.Getenv("API_SERVICE_TOKEN")
client, err := factoryapi.NewClient("http://localhost:8000",
    factoryapi.WithHTTPClient(&http.Client{
        Timeout: 45 * time.Second,
        CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
    }),
    factoryapi.WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
        request.Header.Set("Authorization", "Bearer " + token)
        return nil
    }))
if err != nil {
    return err
}
response, err := client.GetExecution(ctx, "change-1")
if err != nil {
    return err
}
defer response.Body.Close()
// Check response.StatusCode before decoding into factoryapi.Execution.
```

The raw client operations return an HTTP response whose body the caller owns.
For artifacts, use `DownloadArtifact`, check the status, stream `response.Body`
to its destination with `io.Copy`, and close it on every path. Convenience
`WithResponses` methods buffer bodies, so prefer raw operations for downloads or
when applying response-size limits. Execution detail reads are public; ingestion
requires the service credential.

The REST API and A2A transport use `/api/*`; configure clients and workers with
an origin/base URL such as `http://localhost:8000`, without appending `/api`.
Generated clients add the route prefix. Regenerate/update external clients and
roll the API and worker images together when adopting this route change.
`/.well-known/agent-card.json` stays at its standard discovery path and
advertises `/api/a2a`. `/health` remains a compatibility alias for deployed
health probes; new probes should use `/api/health`. Other former unprefixed API
paths are removed.

## Deployment files

Compose mounts the main configuration into API and worker containers and mounts
the template directory into the API. Kubernetes can generate the same files with
Kustomize, without registering any custom resource:

```yaml
configMapGenerator:
  - name: briquettes-factory
    files:
      - factory.yaml=config/factory.yaml
  - name: briquettes-workflow-templates
    files:
      - software-change.yaml=config/workflow-templates/software-change.yaml
```

Mount the first ConfigMap into API and workers and set `FACTORY_CONFIG` to its
`factory.yaml` path. Mount the second into API and set `WORKFLOW_TEMPLATE_DIR`
to its directory. Workers select their map entry using `WORKER_ID`. Agent
settings are defined in factory configuration as described below. Keep
credential values, resources and storage in deployment manifests. Native sandbox
and approval settings belong to factory harness configurations. Changes activate
on service restart; generated ConfigMap names can drive normal deployment
rollouts. The application does not watch the Kubernetes API.

## Agent execution settings

Factory configuration separates reusable `harnesses` from named `agents` and
worker placement. A harness owns its native adapter/settings and MCP selection;
an agent references that harness plus its provider/model/effort and reusable
instructions. The worker selects the native adapter per activity, so Codex and
Claude agents may run sequentially in the same named directory.

```yaml
harnesses:
  codex-development:
    type: codex
    settings:
      approval_policy: never
      sandbox_mode: danger-full-access
      multi_agent: true
    tools:
      trollee: [ListIssues]
  claude-review:
    type: claude
    settings:
      tools: [Read, Agent]
      permission_mode: dontAsk
    tools: {}

agents:
  implementer:
    harness: codex-development
    provider: codex
    model: coding-model
    reasoning_effort: high
    instructions: Make focused changes with appropriate validation.
  reviewer:
    harness: claude-review
    provider: claude
    model: review-model
    instructions: Explain review findings with concrete evidence.
```

This abbreviated example uses illustrative model names. The checked-in factory
uses Codex for the default implementer and reviewer. It also provides
`claude-development` and `claude-implementer` with provider `claude` and model
`glm-5.3`; select `agent: claude-implementer` to use that definition. Any
number of agents may reference one harness with different models and
instructions. A different default MCP selection or native policy uses another
harness configuration. There is no inheritance or generic permissions language.

### Connections and tools

`model_providers` supplies named HTTP(S) connections with `url` and
`api_key_env`. `mcp_servers` supplies connections with `url`, a tool catalog and
optional `bearer_token_env`. Harness `tools` selects server names and tool lists
from that catalog. Omission or an empty map selects no MCP. Each selected server
must name at least one catalog tool. URLs reject embedded credentials, queries
and fragments. Credential fields name worker environment variables, never
values; service-token and process-setting environment names are rejected.

### Agent selection and overrides

Every agent step requires a named `agent`, alongside its type and workspace:

```yaml
- id: implement
  type: agent.implement
  agent: implementer
  workspace: working
  conversation: resume
  agent_overrides:
    model: another-model
    reasoning_effort: high
    tools: {}
  # Task bindings and routes omitted.
```

`agent_overrides` accepts only model, reasoning effort and MCP tools. Omitted
model/effort inherit the agent. Omitted/null tools inherit the harness
selection; an explicit empty map disables MCP, and a nonempty map replaces the
entire selection with validated catalog tools. Overrides affect only that
invocation's resolved settings. They do not edit the reusable definitions. A
workflow cannot override the harness reference, provider or native settings
through this object. Select another named agent for those changes. Non-agent
steps reject agent references and overrides. Worker `agent` defaults and the
former inline `agent` object are removed, with no compatibility reader or
implicit fallback.

Reasoning effort accepts omitted, `none`, `minimal`, `low`, `medium`, `high` or
`xhigh`. Claude rejects `none` and `minimal`. Actual model support is
provider-specific. All named harnesses and agents are validated at catalog
startup, including unused definitions. Unknown references and native settings
for the wrong harness fail before execution.

### Native settings and permissions

Native Codex `settings` supports `approval_policy` (`never`, `on-request`,
`untrusted`), `sandbox_mode` (`danger-full-access`, `workspace-write`,
`read-only`) and boolean `multi_agent`. Defaults remain `never`,
`danger-full-access`, `true`. Native Claude `settings` supports built-in `tools`
and `permission_mode`. Defaults remain `tools: [default]` and `permission_mode:
bypassPermissions`. An empty list disables built-ins; a named list selects
built-ins. Permission modes are `bypassPermissions`, `dontAsk`, `acceptEdits`,
`auto`, `manual`, `plan`. The factory does not answer interactive approval
prompts. Claude review instructions alone do not enforce filesystem read-only
access.

Harness-level `tools` selects MCP; Claude `settings.tools` selects native
built-in tools. Codex filters MCP tools with `enabled_tools`. Claude bypass mode
does not enforce a per-tool allowlist within a registered server. Gateway
authorization is separate. A named harness controls native behavior within the
worker's actual container/OS permissions; it does not establish isolation
between agents sharing that environment.

### Runtime resolution

At submission, the API freezes selected names and detached effective settings,
connections and reusable instructions per step under `agent_settings`.
Activities receive `agent_runtime`, which participates in receipt and retained
conversation identities. Factory edits affect new submissions only. Workers
resolve current credential values at invocation time, permitting rotation.

Private Codex TOML and Claude settings/MCP JSON are regenerated outside the
checkout on every call. Claude receives `--setting-sources ''`,
`--strict-mcp-config`, the selected model and schema. Its provider credential
supplies `ANTHROPIC_AUTH_TOKEN`; `ANTHROPIC_API_KEY` is explicitly empty.
Missing credentials fail before CLI launch. Frozen settings are authoritative;
inherited model/provider variables and native configuration files do not
override them.

A production worker has no fixed `AGENT_BACKEND`. Leave that variable unset; the
frozen runtime selects Codex or Claude per activity. `AGENT_BACKEND=mock` is the
explicit isolated-test substitution. Other values are rejected. The installed
CLI versions remain pinned in the Dockerfile. Capture records the selected
native type, installed version and model separately for each attempt. Fresh mode
deletes its temporary home; resume mode retains its private history and exact
native ID for the same execution/workspace/step.

Reusable agent instructions appear as a labeled section alongside the type-owned
prompt. Workflow `with.instructions` remains task-specific; repository workflow
instruction replacements replace only that step text. Neither replaces the agent
instructions, typed response contract or explicit Git restrictions.

## Workflow YAML and inputs

Template root fields are `schema_version`, `description` (optional), `start`,
`outcomes`, `inputs`, `defaults`, `workspaces`, and `steps`. The filename supplies
the name; an authored `name` is rejected. Unknown fields, duplicate mapping keys, YAML
anchors/aliases, and multiple YAML documents are rejected. A workflow has 1–100
steps. Names and step IDs use 1–80 letters, digits, underscores, or hyphens;
every step must be reachable from `start`. Array order does not select execution
order: routes do.

Each input declaration has `type`, optional `description`, optional `required`,
and an optional string `default`. Submitted values are strings; undeclared
inputs are rejected.

| Input type | Validation |
| --- | --- |
| `string` | Required values must be nonblank |
| `url` | Absolute HTTP(S) URL without embedded credentials |
| `repository_url` | HTTPS GitHub repository URL without embedded credentials |
| `git_branch` | Valid branch name, excluding `HEAD` and option-like names |

An optional value may be absent; absence differs from an empty string. Defaults
are checked against their declared types. Computed defaults (`default_from`) are
unsupported. No working branch is generated automatically. The software-change
template requires resolved `repository`, `base_branch`, `working_branch`, and
`task_title`; only the latter two are supplied by the caller; `task_description`
and `issue_url` are optional. Other workflows declare their own inputs. Checkout
preparation rejects a working branch equal to the base branch. Both task fields
enter implementation and review prompts. In this template, the task title
supplies the PR title and the implementation summary supplies its body.

### Descriptions and discovery

Templates may add an optional top-level `description` explaining their purpose
and when to choose them, and a `description` on any input declaration:

```yaml
description: Implement a repository change and submit it for review.
inputs:
  task_title:
    type: string
    required: true
    description: Summarize the desired change in a short action-oriented title.
```

Each description is plain text, limited to 4,096 Unicode characters; YAML block
strings can preserve multiple lines. Existing templates may omit descriptions.
`GET /api/repositories/{repository_id}/workflows` exposes workflow and input
descriptions alongside input types, required flags, and defaults for dashboard
and machine discovery clients. The dashboard shows complete help beneath each described input and links it to the field for
assistive technology. Text is displayed literally, without HTML or Markdown
execution. Descriptions are informational metadata: they do not grant
permissions, supply executable instructions, or change input validation,
defaults, routing, or execution authorization. Use agent-step `instructions` for
execution guidance, and avoid putting secrets in public discovery metadata.

## Steps, routes, retries, and polling

A step contains `id`, `type`, routing through a `workspace` or `worker`, `with`,
`routes`, optional `poll`, and optional policy overrides. Agent steps also
select `agent`, optional `agent_overrides` and `conversation`. Its ID names a
graph node; behavior comes from the selected step type and its contract.
Multiple steps can use the same type with different bindings and instructions.

Each step type outcome needs a route, except a pending outcome handled by
`poll`. Route targets are step IDs or `end:<declared-outcome>`. Unknown outcomes
or targets are rejected. Steps run serially within an execution.

Policy resolves from built-in defaults, then workflow `defaults`, then step
overrides:

| Field | Default | Constraint |
| --- | --- | --- |
| `timeout` | `15m` | Positive activity execution timeout |
| `schedule_timeout` | `45m` | At least `timeout`; includes queueing and retries |
| `attempts` | `2` | 1–10 Temporal attempts per activity |
| `max_visits` | `1` | 1–100 entries into this configured step |
| `on_limit` | Required in effective configuration | Must name a declared terminal outcome |

A new graph entry increments the step's visit count. Exceeding `max_visits`
fails with `StepVisitLimitExceeded` without invoking another activity. The
failure details include the exhausted step, visit limit, configured `on_limit`
outcome, and last step result/feedback. `on_limit` remains a declared
terminal-outcome reference for diagnostics; it does not make limit exhaustion
successful. Infrastructure retries stay in the same visit and repeat that step's
one activity. Preparation, agent work, commit and push each have their own
configured step policy. Exhausted operational retries fail the execution rather
than following a business route.

CI can declare `poll: {outcome: pending, interval: 30s, timeout: 30m}`. The
interval and timeout must be positive. Pending cannot also have a route. Each
pending result causes a durable Temporal timer and a new inspection with the
same inputs, within the same visit. The overall deadline covers inspection and
waiting; expiry fails with a polling timeout. Workers do not sleep between
polls. A CI step without polling must route `pending` explicitly.

Sources: [graph validation](../internal/workflows/definition/validate.go),
[policy defaults](../internal/workflows/definition/policy.go), and [step
execution](../internal/workflows/orchestrator/dispatch.go).

## Input bindings

Each `with` field supplies either `{value: <literal>}` or `{from: <reference>,
default: <optional-literal>}`. A default applies when a reference is absent, not
when its value has the wrong type or is empty. Step type declarations determine
field names and value types.

| Reference | Value |
| --- | --- |
| `inputs.<name>` | Normalized workflow input |
| `request.workflow` | Selected workflow name |
| `incoming.<field>` | Export from the immediately preceding completed step |
| `steps.<step-id>.<field>` | Export from that step's latest completed visit |

Repository and branch values use `inputs.*`; they are not `request.*` fields.
References must name declared inputs or exports with compatible types. When a
reference may be absent on a path, supply a default or bind an optional step
input field. Arbitrary JSON paths, interpolation, functions, and environment
reads are unsupported. Only explicitly bound context enters activity requests.

For example, the template binds `incoming.candidate` and `incoming.feedback` on
implementation. Both are absent on initial entry; the optional candidate is
omitted and feedback uses its empty default. A CI or review rejection supplies
the exact candidate and feedback for the next visit. Named outputs keep the
latest completed visit; execution history retains all completed visits. Inputs
stay fixed across activity retries and pending polls.

## Supported step types

`type` selects a registered step type and its input/output contract. `id` names
one configured instance in the workflow. There is no separate contract selector.
Each configured step invokes one business activity; retries and pending polls
repeat that activity according to workflow policy.

- `agent.implement`: requires `task_title`, `repository`, `base_branch`, and
`working_branch`. Optional inputs are `task_description`, `instructions`,
`issue_url`, `feedback`, and `candidate`. Outcome: `completed`. Exports:
`summary`, `commit_title`, and `workspace`.
- `agent.review`: requires `task_title` and `candidate`. Optional inputs are
`task_description`, `instructions`, `issue_url`, and `checks`. Outcomes:
`approved` and `changes_requested`. Exports: `summary`, `feedback`,
`commit_title`, and `workspace`.
- `agent.report`: requires `task_title`. Optional inputs are `task_description`,
`instructions`, `issue_url`, and `feedback`. Outcome: `completed`. Exports:
`summary`, `report`, and `workspace`.
- `workspace.prepare`: accepts either a `candidate` or `repository`,
`base_branch`, and `working_branch`. An optional `source_workspace` selects a
local committed source on the same worker. Outcome: `completed`. Exports:
`candidate` and `workspace`.
- `git.commit`: requires `commit_title` and `summary`; accepts optional
`feedback`. Outcomes: `committed` and `unchanged`. Exports: `candidate` and
`workspace`.
- `git.push`: requires `candidate`. Outcome: `completed`. Exports: `candidate`
and `workspace`.
- `github.pr.create`: requires `candidate`, `base_branch`, `title`, and `body`.
Outcome: `completed`. Exports: `url`.
- `github.ci.inspect`: requires `candidate`. Outcomes: `pending`, `passed`, and
`failed`. Exports: `candidate`, `checks`, and `feedback`.

Agent step types share the agent briquettes and configurable agent settings. Each
owns its task inputs, prompt construction, response validation, and outcomes.
Task fields are inputs declared by that type, rather than universal agent
execution settings. Their owning modules live under
`internal/workflows/steps/agent/{implement,review,report}`.

Agent JSON responses require an explicit `code`: `completed` for implementation
and report, or `approved` or `changes_requested` for review. The code is the
sole review decision. Missing or unknown codes and malformed responses are
activity errors subject to the configured retry policy.

All responses require a nonblank summary within the existing summary limit. The
model-facing schemas require every field for strict structured output.
Implementation and review require a valid commit title; review rejection
requires actionable feedback, and report requires nonblank content. Successful
responses retain their receipt-based recovery. Operational failures keep their
existing retry policies, and exhausted retries or revision visits fail the
execution.

Implementation and review run the agent in the selected named workspace. The
workflow explicitly schedules preparation, commit, and push steps and chooses
what follows review. Agent steps return their accepted answers without implicit
Git publication. `git.commit` leaves the commit unchanged when there are no file
changes. Each explicit step has its own invocation identity and retry policy.
The worker composes each message as:

```text
<commit_title>

Summary:
<summary>

Review feedback:
<feedback>
```

The feedback section is omitted when returned feedback is absent or blank.
Incoming feedback guides the coder but is not automatically copied into its
commit. Messages preserve multiline summaries and feedback without truncation.
Retries recover the same commit. Reports return no commit title and create no
commit. Report runs one agent activity and exports a Markdown artifact
reference.

Preparation, commit, and push are configurable steps. Candidates contain
`repository`, `base_commit`, `commit`, and `working_branch`; consumers verify
the exact SHA and baseline ancestry. An optional review `checks` report must be
valid and match the candidate commit. Its status may be pending, passed or
failed; workflow routes decide whether review runs. The configured graph
controls whether checks run before or after any agent work.

Sources: [step contracts](../internal/workflows/steps/contract.go), [binding
construction](../internal/workflows/definition/resolve_bindings.go),
[implementation](../internal/workflows/steps/agent/implement/contract.go),
[review](../internal/workflows/steps/agent/review/contract.go), and [Git
steps](../internal/workflows/steps/codevisit/executor.go).

## Workers, workspaces, and instructions

The main configuration's `workers` map declares `queue`, `revision`,
`operations`, and optional `workspace_group`. Map keys supply IDs; `WORKER_ID`
selects one. Queues must be distinct, and workers advertising agent step types
require workspace groups. API and workers read the same `FACTORY_CONFIG`;
workers do not need the template directory. The API freezes selected worker
metadata per execution. Templates select worker IDs but cannot grant
capabilities or configure private credentials, native agent settings, or
storage.

Workspace identity is `(execution_id, group, name)`. Its checkout lives at
`WORKSPACE_ROOT/executions/<execution>/<group>/workspaces/<name>/workspace`.
`workspace_group` is the worker's storage grouping, independent of agent role
and workflow workspace name. Distinct configured workers used by one execution
cannot claim the same group. It is not a Unix user or a permission boundary.

The same named workspace retains tracked/untracked files across steps and
visits. A different name selects another directory on that worker. An explicit
new `workspace.prepare` visit authorizes refreshing its destination, including
discarding destination edits. Retrying an old prepare recovers its original
result without resetting newer files. A local `source_workspace` copies the
exact committed candidate, excludes dirty/untracked changes, and requires the
same worker and distinct source/destination names. No push is needed.

Workspace steps run in exclusive per-step Temporal sessions. The manager restores
saved state before business work, collects it afterward, and cleans up only after
Save succeeds. The next step may run on another worker. Activity retries reuse
working files; session recovery restores the latest complete saved state, with
up to three session attempts in the same visit. Unsaved interrupted work can be
lost and repeated. Save/Cleanup retries do not repeat completed business work.

See [storage and recovery](operations/storage-and-recovery.md) for transfer,
retention, cancellation, worker loss and reset semantics.

Implementation/review prompts require the existing branch, uncommitted edits and
no agent commit/push/PR, branch switching, worktrees, reset, rebase or merge.
These constraints override repository guidance about starting new work while
preserving other repository guidance. They are independent of configurable
instructions and do not apply to report prompts.

`conversation: fresh` is the default. `resume` retains the exact native home and
ID for the same execution/workspace/step/effective settings. Different steps
have separate conversations even when they use the same agent and files. Missing
or incompatible established history fails explicitly. Accepted-answer or
completion receipts skip another native call. After unfinished work, the retry
sees preserved files and the same task/feedback, with configured native
continuation. There is no turn journal or special recovery prompt.

## GitHub PRs and CI

`github.pr.create` verifies the candidate branch's SHA and reuses a matching
open repository/head/base PR or creates one. Lost replies reconcile through
lookup restricted to open PRs. Historical closed or merged PRs do not block branch
reuse, including after branch deletion and recreation. Ambiguous or mismatched
open PRs fail, and returned PRs must be open and unmerged. The title uses the
first nonblank line of the bound `title`, capped at 256 runes. Placement belongs
to the workflow; there is no automatic merge or workflow dispatch.

The sole CI activity is `InspectGitHubCIV1`. It inspects reported check runs,
suites, and commit statuses for the exact candidate SHA. The latest check within
each app/suite/name and latest status per context win. An observed failure
returns `failed`; absent or unfinished checks remain `pending`; a nonempty set
of successful checks/statuses passes only when no discovered suite is pending or
failed. Skipped, neutral, cancelled, and timed-out checks do not pass.

Feedback includes bounded check identities, URLs, annotations, and available
failed Actions log excerpts. Reports contain `status`, `feedback`,
`candidate_commit`, and optional `results` and `log_artifact`. The current
inspector includes diagnostics inline and does not produce a log artifact. It
cannot detect expected checks GitHub has not reported or checks created later.
It does not read branch protection, dispatch workflows, or rerun them. Completed
results do not change when external checks rerun later.

Workflow/event/required-job selection and old CI payloads are unsupported. There
is no alternate CI implementation or old-history compatibility path. The GitHub
worker needs contents/checks/statuses/Actions read and pull requests read/write
access; agent workers use their separately configured Git transport.

## Results and limits

Running status exposes `execution_progress`; completion exposes
`execution_result` with a terminal business outcome and ordered completed-visit
history. Exhausted operational retries instead fail the execution. Artifact
references contain `id`, SHA-256 `digest`, and `media_type`; download bytes
through `/api/executions/<execution_id>/artifacts/<artifact_id>` when the API
can access their store.

Execution state, visit identity and SSE delivery are described in [execution
state and output](events.md).

| Limit | Value |
| --- | --- |
| Workflow or worker YAML | 256 KiB per file |
| Frozen execution snapshot | 1 MiB |
| Submitted string input | 16 KiB per value |
| Encoded operation result | 64 KiB, including publication fields |
| Project instruction contents | 64 KiB combined |
| Proposed commit title | 256 bytes, nonblank single-line UTF-8 without CR, LF or NUL |
| Agent summary / review feedback | 16 KiB each |
| Complete mechanical commit message | 34 KiB, nonblank UTF-8 without NUL |

An oversized structured result is an error; report content is stored as an
artifact rather than embedded in the step result. No run input raises these
application limits.
