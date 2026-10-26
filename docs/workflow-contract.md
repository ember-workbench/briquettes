# Workflow and worker contract

This reference describes the current implementation with `schema_version: 1`.
Use the [software-change example](../config/workflow-templates/software-change.yaml) for
a complete coding workflow and [How briquettes works](how-it-works.md) for
execution and recovery details. Dated [implementation records](superpowers/README.md)
describe earlier revisions.

## Submission and configuration loading

HTTP submissions contain configured repository ID `repository`, repository-local
`workflow`, `inputs`, and optional `job_id`. The API generates a job ID when omitted.
REST submission is public for now; history intake, cancellation, artifact publication,
and A2A keep their service-token authentication.

The API loads `FACTORY_CONFIG` (default `config/factory.yaml`) and
`WORKFLOW_TEMPLATE_DIR` (default `config/workflow-templates`) at startup. Main
configuration contains `schema_version`, `repositories`, and `workers`, plus optional
`model_providers` and `mcp_servers`. Each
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

Template filenames supply template IDs. The API rejects unknown template/step/worker
references, instruction replacements for non-agent steps, and invalid definitions
at startup. It replaces configured instructions on a detached template copy;
omitted replacements keep template defaults. Repository workflow IDs are local to
the repository, so two uses can share a template without sharing instructions.

Repository URL and base branch are injected into declared workflow inputs from
configuration; submitting either as an input is rejected. A2A uses
`metadata.factory.repository`, `metadata.factory.workflow`, and
`metadata.factory.inputs`. Message text never supplies an implicit task.

Files use strict YAML and the existing 256 KiB individual file limit. The API
freezes effective instructions, input values, repository/workflow/template identity,
worker metadata, configuration provenance, and a snapshot digest in Temporal.
Target repository changes do not alter configuration. Configuration snapshots do
not change the existing Git checkout/candidate semantics.

A valid duplicate job ID addresses the first accepted execution instead of
replacing its inputs. Temporal history retention bounds deduplication.
Catalog reads come from configuration, including repositories with zero runs;
the database stores execution activity rather than editable catalog entities.

Sources: [submission](../internal/api/submission.go),
[catalog loading](../internal/definition/catalog_load.go), and
[configuration resolution](../internal/definition/catalog_resolve.go).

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
`factory.yaml` path. Mount the second into API and set `WORKFLOW_TEMPLATE_DIR` to
its directory. Workers select their map entry using `WORKER_ID`. Agent settings can
be defined in factory configuration as described below. Keep credential values,
sandbox policy, resources, and storage in the deployment manifests.
Changes activate on service restart; generated ConfigMap names can drive normal
deployment rollouts. The application does not watch the Kubernetes API.

## Agent execution settings

See the [factory configuration](../config/factory.yaml). The
`model_providers` map defines named HTTP(S) model connections using `url` and
`api_key_env`. The `mcp_servers` map defines HTTP(S) MCP connections using `url`,
an explicit `tools` list, and optional `bearer_token_env`. Environment fields are
names of credentials supplied to workers, never their values. URLs cannot contain
embedded credentials, query strings, or fragments. Reserved service-token and
process-setting environment variables cannot be used as credential references.

An agent worker may declare an `agent` object with:

- `harness`: `codex`, `claude`, or `mock` for local testing. The deployed worker
  backend must match; mock workers execute configured workflows without calls.
- `provider`: a key in `model_providers`.
- `model`: the required default model identifier, interpreted by that provider.
- `reasoning_effort`: optional `none`, `minimal`, `low`, `medium`, `high`, or `xhigh`.
  Claude accepts omitted effort or `low`, `medium`, `high`, `xhigh`; it rejects
  `none` and `minimal`. Actual model support remains provider-specific.
- `tools`: the default selection from the MCP catalog, using server names mapped
  to tool lists.
  Omission or `{}` selects no MCP servers.

An `agent.run` step can declare `agent` alongside `with`, for example:

```yaml
agent:
  model: another-model
  reasoning_effort: high
  tools: {}
```

The step may override only model, reasoning effort, and tools. Omitted model and
effort inherit worker defaults. Omitted/null `tools` inherits the worker selection;
an explicitly empty map disables MCP tools. An explicit nonempty map replaces the
entire default selection, rather than merging. Selected server entries must name
at least one tool from that server's catalog entry. Provider, harness, connections,
and credential references cannot be overridden by a step. MCP server/gateway
authorization is configured separately. Non-agent steps reject `agent`; step overrides
require worker defaults. Unsupported configured harnesses fail at catalog startup.

The API validates the catalog at startup and freezes effective settings and selected
connection definitions per step under execution `agent_settings`. Connection or
default edits affect subsequent submissions only. Activities receive this runtime
in `agent_runtime`; it participates in receipt input digests. Retries preserve it.
The snapshot includes credential environment names only; credential values are
resolved in the worker at execution time, allowing credential rotation.

Configured Codex attempts generate a fresh `config.toml` outside the checkout in
the private session home, set `CODEX_HOME`, and clean up the session after invocation.
Legacy native files, `AGENT_MODEL`, and `OPENAI_BASE_URL` do not override frozen
settings. Missing referenced credentials fail before launching the CLI. The runtime
is request-local, so concurrent invocations cannot change each other's settings.

Configured Claude attempts generate private settings and HTTP MCP JSON, select
them explicitly with `--settings`, `--setting-sources ''`, `--mcp-config`, and
`--strict-mcp-config`, and pass the frozen model/effort. The provider credential
reference supplies `ANTHROPIC_AUTH_TOKEN`; `ANTHROPIC_API_KEY` is explicitly empty.
Worker `agent.claude` settings control built-in tool availability and permission
mode. Defaults are `tools: [default]` and `permission_mode: bypassPermissions`,
for both implementation and review, so native shell and subagent tools are
available. `tools: []` disables built-ins; a named list selects built-ins. Supported
permission modes are `bypassPermissions`, `dontAsk`, `acceptEdits`, `auto`, `manual`,
and `plan`. Restrictive modes may deny tools or require interaction; the factory
does not answer permission prompts. Review instructions express whether edits
are appropriate; Claude's `ReadOnly` request does not enforce filesystem access.

Worker `agent.codex` settings control `approval_policy` (`never`, `on-request`,
`untrusted`), `sandbox_mode` (`danger-full-access`, `workspace-write`, `read-only`),
and `multi_agent` (boolean). Defaults are `never`, `danger-full-access`, and `true`.
They apply to both implementation and review, taking precedence over the legacy
`CODEX_EXTERNAL_SANDBOX` setting and request role for configured executions.

Only the matching harness block is accepted. Execution settings are worker-owned;
steps cannot override them. Defaults and custom values are copied into frozen
runtime snapshots, so edits affect new submissions while retries retain policy.
Previously frozen runtimes without execution settings receive these defaults;
legacy Codex invocations without a runtime keep their existing sandbox behavior.

MCP selection registers the selected servers and records selected tool metadata.
Codex additionally filters native MCP tools using `enabled_tools`. Claude bypass
mode does not enforce a per-tool allowlist within a registered server. Gateway
permission enforcement is separate planned work; this change does not implement
it. Empty MCP selection disables native/checkout MCP discovery. MCP bearer tokens exist only
in the private invocation files and are never part of frozen settings or history.

Model/reasoning metadata is recorded per attempt, with tool/connection selection
in the existing session-context artifact. Configuration placement alone does not
hide it from the current agent shell. Approval and sandbox policy are worker-owned factory
settings, independent of workflow model and MCP selection. Built-in filesystem and
shell tools are not controlled by the MCP selection map.

Existing catalogs without worker `agent` settings and previously frozen executions
without `agent_settings` retain native/environment fallback behavior. Keep native
mounts until old jobs depending on them have drained. The checked-in factory configuration defines Codex model/provider defaults and
the coder's Trollee selection directly. Compose supplies credentials and the legacy Codex sandbox fallback; configured
execution policy, model IDs and provider URLs are edited in `factory.yaml`, rather than
`CODER_MODEL`, `REVIEWER_MODEL`, or `CODEX_BASE_URL` environment settings. Roll out a supporting application
image and factory configuration together. The Claude/shared-payload rollout also
requires migration 000004, which intentionally discards existing API history; see
[execution history](execution-history.md#fresh-history-rollout).

## Workflow YAML and inputs

Template root fields are `schema_version`, `start`, `outcomes`, `inputs`,
`defaults`, and `steps`. The filename supplies the name; an authored `name` is rejected. Unknown fields, duplicate mapping keys, YAML
anchors/aliases, and multiple YAML documents are rejected. A workflow has 1–100
steps. Names and step IDs use 1–80 letters, digits, underscores, or hyphens;
step IDs beginning with the `internal-` prefix are reserved. Every step must
be reachable from `start`. Array order does not select execution order: routes do.

Each input declaration has `type`, optional `required`, and an optional string
`default`. Submitted values are strings; undeclared inputs are rejected.

| Input type | Validation |
| --- | --- |
| `string` | Required values must be nonblank |
| `url` | Absolute HTTP(S) URL without embedded credentials |
| `repository_url` | HTTPS GitHub repository URL without embedded credentials |
| `git_branch` | Valid branch name, excluding `HEAD` and option-like names |

An optional value may be absent; absence differs from an empty string. Defaults
are checked against their declared types. Computed defaults (`default_from`)
are unsupported. No working branch is generated automatically. The
software-change template requires resolved `repository`, `base_branch`,
`working_branch`, and `task_title`; only the latter two are supplied by the caller;
`task_description` and `issue_url` are optional. Other workflows declare
their own inputs. Checkout preparation rejects a working branch equal to the
base branch.

## Steps, routes, retries, and polling

A step contains `id`, `operation`, `worker`, `with`, `routes`, optional `poll`,
and optional policy overrides. Its ID names a graph node; behavior comes from
the operation and its declared result contract. Multiple steps can use the same
operation with different bindings and instructions.

Each operation outcome needs a route, except a pending outcome handled by
`poll`. Route targets are step IDs or `end:<declared-outcome>`. Unknown outcomes
or targets are rejected. Operations run serially within a job.

Policy resolves from built-in defaults, then workflow `defaults`, then step
overrides:

| Field | Default | Constraint |
| --- | --- | --- |
| `timeout` | `15m` | Positive activity execution timeout |
| `schedule_timeout` | `45m` | At least `timeout`; includes queueing and retries |
| `attempts` | `2` | 1–10 Temporal attempts per activity |
| `max_visits` | `1` | 1–100 entries into this configured step |
| `on_limit` | `end:changes_requested` | Must name a declared terminal outcome |

A new graph entry increments the step's visit count. Exceeding `max_visits`
fails with `StepVisitLimitExceeded` without invoking another activity. The failure
details include the exhausted step, visit limit, configured `on_limit` outcome,
and last step result/feedback. `on_limit` remains a declared terminal-outcome
reference for diagnostics; it does not make limit exhaustion successful.
Historical executions replay with their original completion behavior.
Infrastructure retries
stay in the same visit. Implementation/review apply the effective activity
policy independently to checkout, agent, commit, and push. Exhausted
operational retries fail the execution rather than following a business route.

CI can declare `poll: {outcome: pending, interval: 30s, timeout: 30m}`. The
interval and timeout must be positive. Pending cannot also have a route.
Each pending result causes a durable Temporal timer and a new inspection with
the same inputs, within the same visit. The overall deadline covers inspection
and waiting; expiry fails with a CI-wait timeout. Workers do not sleep between
polls. A CI step without polling must route `pending` explicitly.

Sources: [graph validation](../internal/definition/validate.go),
[policy defaults](../internal/definition/policy.go), and
[step execution](../internal/orchestrator/dispatch.go).

## Input bindings

Each `with` field supplies either `{value: <literal>}` or
`{from: <reference>, default: <optional-literal>}`. A default applies when a
reference is absent, not when its value has the wrong type or is empty.
Operation declarations determine field names and value types.

| Reference | Value |
| --- | --- |
| `inputs.<name>` | Normalized workflow input |
| `request.workflow` | Selected workflow name |
| `incoming.<field>` | Export from the immediately preceding completed step |
| `steps.<step-id>.<field>` | Export from that step's latest completed visit |

Repository and branch values use `inputs.*`; they are not `request.*` fields.
References must name declared inputs or exports with compatible types. When
a reference may be absent on a path, supply a default or bind an optional
operation field. Arbitrary JSON paths, interpolation, functions, and environment
reads are unsupported. Only explicitly bound context enters activity requests.

For example, the template binds `incoming.candidate` and
`incoming.feedback` on implementation. Both are absent on initial entry;
the optional candidate is omitted and feedback uses its empty default. A CI or
review rejection supplies the exact candidate and feedback for the next visit.
Named outputs keep the latest completed visit; execution history retains all
completed visits. Inputs stay fixed across activity retries and pending polls.

## Supported operations

These are the public YAML operations. `outcome` selects a route; exported fields
are available through bindings. Optional inputs are listed separately.

| Operation / result contract | Required `with` fields | Optional `with` fields | Outcomes | Exports |
| --- | --- | --- | --- | --- |
| `agent.run` / `implementation` | `result_contract`, `task_title`, `repository`, `base_branch`, `working_branch` | `task_description`, `instructions`, `instruction_files`, `issue_url`, `feedback`, `candidate` | `completed` | `summary`, `commit_title`, `candidate`, `working_branch` |
| `agent.run` / `review` | `result_contract`, `task_title`, `candidate` | `task_description`, `instructions`, `instruction_files`, `issue_url`, `checks` | `approved`, `changes_requested` | `summary`, `feedback`, `commit_title`, `candidate`, `working_branch` |
| `agent.run` / `report` | `result_contract`, `task_title` | `task_description`, `instructions`, `instruction_files`, `issue_url`, `feedback` | `completed` | `summary`, `report` |
| `github.pr.create` | `candidate`, `base_branch`, `title`, `body` | — | `completed` | `url` |
| `github.ci.inspect` | `candidate` | — | `pending`, `passed`, `failed` | `candidate`, `checks`, `feedback` |

`result_contract` must be a literal `implementation`, `review`, or `report`.
Agent JSON responses may include an explicit `code`: `completed` for implementation
and report, `approved` or `changes_requested` for review, or `blocked`/`failed`
for any contract. Legacy responses without a code retain their existing behavior;
review can still supply `approved`, but conflicting normal codes/verdicts are
rejected. Unknown codes and malformed responses are activity errors.

`blocked` means required access, evidence, tools, or human intervention prevents
completion; `failed` reports inability to complete the task. Both require a
nonblank summary within the existing summary limit. The model-facing schemas
require all fields for strict structured output: failures use empty strings for
unused commit title, feedback, or report, and a null review verdict. These fields
carry no success requirement on failure. The decoder also accepts older/minimal
answers and successful receipts. The activity returns non-retryable `AgentFailure`
with the code and summary in error details, without saving either an accepted-answer
or completion receipt. A later manual retry of the same invocation runs the agent
again, so fixing access or another blocker can change the result. This stops
automatic retries of an explicit failure; operational failures keep their existing
retry policies. Successful responses retain their receipt-based recovery.
Failure codes are not graph outcomes and need no YAML routes. Implementation/review
stop before commit/push, report does not publish partial content, and previously
published commits and existing PRs remain available for manual intervention.

Implementation and review complete through checkout → agent → commit → push.
Each phase retries independently on the selected worker, using one visit
workspace. After successful push, the complete result is validated before routing.
Reviewers may edit files; those edits are committed and pushed even when the
review outcome requests changes. No-change completions create an empty commit.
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
Retries recover the same commit. Reports return no commit title and create no commit.
Report runs one agent activity and exports a Markdown artifact reference.

Checkout, commit, and push are internal activities, not configurable YAML
operations. YAML cannot expose local workspace paths or omit/reorder those
completion phases. A code-producing step returns only after its candidate is
published. Candidates contain `repository`, `base_commit`, `commit`, and
`working_branch`; consumers fetch the exact SHA and verify baseline ancestry.
An optional review `checks` report must be passed and match the candidate commit.

Sources: [operation declarations](../internal/operations/contracts.go),
[binding construction](../internal/operations/bindings.go),
[result validation](../internal/operations/results.go), and
[code-visit execution](../internal/orchestrator/code_visit.go).

## Workers, workspaces, and instructions

The main configuration's `workers` map declares `queue`, `revision`,
`operations`, and optional `workspace_owner`. Map keys supply IDs; `WORKER_ID`
selects one. Queues must be distinct, and `agent.run` workers require workspace
owners. API and workers read the same `FACTORY_CONFIG`; workers do not need the
template directory. The API freezes selected worker metadata per execution.
Templates select worker IDs but cannot grant capabilities or configure private
credentials, native agent settings, or storage.

`internal/definition` parses configuration, validates bindings, resolves input
defaults and execution policy, and freezes the execution snapshot. `internal/operations` declares
supported behavior and constructs/validates typed messages. The orchestrator
interprets the frozen graph; workers perform the effects.

Submission/status messages belong to `api`; workflow/worker models, frozen
snapshots, and policy belong to `definition`. Shared invocation identity,
progress, and result history belong to `execution`. Bindings belong to
`operations`. Domain messages and constants live in `gitops`, `githubpr`,
`githubci`, and `agent`; references belong to `workspace` and `artifact`.
There is no generic contracts package. Importing a domain's messages does not
perform its external effects.

Workspace identity is `(job_id, owner_id, step_id, visit)`. New visits get fresh
directories; retries retain partial edits, dependencies, notes, and recovery
records. The checkout lives in `workspace/`, with metadata and notes beside it.
An agent retry verifies the prepared checkout without fetching or replacing its
edits. Workers exchange published Git references rather than local paths.
Durable storage and fencing are deployment responsibilities.

Agents receive a fresh native session for each invocation. New templates use
inline `with.instructions.value` text; named repository workflows can replace that
text for individual agent steps. Instructions are resolved before execution and
retained in the accepted snapshot. New templates reject `instruction_files`.
Legacy accepted snapshots can still read their selected project instruction files
under the existing path and size restrictions. Recovery from an accepted answer
or receipt does not rerun the agent, and commit/push failures retry their own phase.

## GitHub PRs and CI

`github.pr.create` verifies the candidate branch's SHA and reuses a matching open
repository/head/base PR or creates one. Lost replies reconcile through lookup.
Closed, merged, ambiguous, or mismatched PRs fail. The title uses the first
nonblank line of the bound `title`, capped at 256 runes. Placement belongs to the
workflow; there is no automatic merge or workflow dispatch.

The sole CI activity is `InspectGitHubCIV1`. It inspects reported check runs,
suites, and commit statuses for the exact candidate SHA. The latest check within
each app/suite/name and latest status per context win. An observed failure
returns `failed`; absent or unfinished checks remain `pending`; a nonempty set
of successful checks/statuses passes only when no discovered suite is pending
or failed. Skipped, neutral, cancelled, and timed-out checks do not pass.

Feedback includes bounded check identities, URLs, annotations, and available
failed Actions log excerpts. Reports contain `status`, `feedback`,
`candidate_commit`, and optional `results` and `log_artifact`. The current
inspector includes diagnostics inline and does not produce a log artifact.
It cannot detect expected checks GitHub has not reported or checks created
later. It does not read branch protection, dispatch workflows, or rerun them.
Completed results do not change when external checks rerun later.

Workflow/event/required-job selection and old CI payloads are unsupported.
There is no alternate CI implementation or old-history compatibility path.
The GitHub worker needs contents/checks/statuses/Actions read and pull requests
read/write access; agent workers use their separately configured Git transport.

## Results and limits

Running status exposes `execution_progress`; completion exposes
`execution_result` with a terminal business outcome and ordered completed-visit
history. Exhausted operational retries instead fail the execution. Artifact
references contain `id`, SHA-256 `digest`, and `media_type`; download bytes through
`/jobs/<job_id>/artifacts/<artifact_id>` when the API can access their store.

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
artifact rather than embedded in the step result. No job input raises these
application limits.
