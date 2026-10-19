# Workflow and worker contract

This reference describes the current implementation with `schema_version: 1`.
Use the [software-change example](../tests/fixtures/slug-project/.midnight/workflows/software-change/workflow.yaml) for
a complete coding workflow and [How briquettes works](how-it-works.md) for
execution and recovery details. Dated [implementation records](superpowers/README.md)
describe earlier revisions.

## Submission and configuration loading

HTTP submissions contain `workflow`, `inputs`, and optional `job_id`. The API
generates an ID when omitted. `inputs.repository` and `inputs.base_branch` locate
`.midnight/workflows/<workflow>/workflow.yaml` in the target repository. They are required
even for report workflows and must also be declared as workflow inputs. There
is no bundled workflow fallback. The YAML's `name` must match the requested name.

A2A submissions use `metadata.factory.workflow` and `metadata.factory.inputs`.
Reusing `messageId` addresses the same generated job ID. Message text does not
populate `inputs.task`; all inputs are explicit in both transports.

Workflow retrieval uses the configured Git transport, with a 30-second timeout
and a 256 KiB file limit. Missing branches/files, invalid YAML, invalid locators,
and invalid configuration reject submission; transport failures are service
errors. The API freezes the definition, normalized inputs, source commit/path,
request context, selected worker descriptors, and their digest in Temporal.
Later repository changes affect later submissions. Source pinning fixes the
configuration; it does not pin an initial coding checkout to that same commit.

A valid duplicate job ID addresses the first accepted execution, rather than
replacing its inputs. Temporal history retention bounds that deduplication window.

Sources: [submission](../internal/api/submission.go),
[repository loading](../internal/repositoryworkflow/load.go), and
[configuration resolution](../internal/definition/resolve.go).

## Workflow YAML and inputs

The root fields are `schema_version`, `name`, `start`, `outcomes`, `inputs`,
`defaults`, and `steps`. Unknown fields, duplicate mapping keys, YAML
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
software-change example requires explicit `repository`, `base_branch`,
`working_branch`, and `task`; `issue_url` is optional. Other workflows declare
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
ends at `on_limit` without invoking another activity. Infrastructure retries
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
| `agent.run` / `implementation` | `result_contract`, `task`, `repository`, `base_branch`, `working_branch` | `instructions`, `instruction_files`, `issue_url`, `feedback`, `candidate` | `completed` | `summary`, `commit_message`, `candidate`, `working_branch` |
| `agent.run` / `review` | `result_contract`, `task`, `candidate` | `instructions`, `instruction_files`, `issue_url`, `checks` | `approved`, `changes_requested` | `summary`, `feedback`, `commit_message`, `candidate`, `working_branch` |
| `agent.run` / `report` | `result_contract`, `task` | `instructions`, `instruction_files`, `issue_url`, `feedback` | `completed` | `summary`, `report` |
| `github.pr.create` | `candidate`, `base_branch`, `title`, `body` | — | `completed` | `url` |
| `github.ci.inspect` | `candidate` | — | `pending`, `passed`, `failed` | `candidate`, `checks`, `feedback` |

`result_contract` must be a literal `implementation`, `review`, or `report`.
Implementation and review complete through checkout → agent → commit → push.
Each phase retries independently on the selected worker, using one visit
workspace. After successful push, the complete result is validated before routing.
Reviewers may edit files; those edits are committed and pushed even when the
review outcome requests changes. No-change completions reuse the existing HEAD.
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

Deployment-owned YAML files in `WORKER_DIR` (default `config/workers`) declare
`queue`, `revision`, `operations`, and optional `workspace_owner`. The filename
supplies the worker ID; `WORKER_ID` selects one at startup. Queues must be
distinct. Workers advertising `agent.run` require a workspace owner. The API
loads the same descriptors for validation and freezes the selected ones per
execution. Workflow YAML chooses a worker ID but cannot grant capabilities or
configure credentials, tools, queues, or storage.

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

Agents receive a fresh native session for each invocation. Prompt order is the
fixed execution protocol, ordered project instruction files, optional inline
instructions, and task/context. `instruction_files` is an ordered list under
the selected workflow's folder beside `workflow.yaml` in the checkout. For example,
`instruction_files: {value: [IMPLEMENT.md]}` selects
`.midnight/workflows/software-change/IMPLEMENT.md` for `software-change`. The
orchestrator resolves workflow-relative paths into repository-relative activity inputs;
the worker reads those files and inserts their contents into the prompt. Files must
remain within the selected workflow directory,
including symlink targets, and contain UTF-8 text with at most 64 KiB combined.
The selected workflow folder itself must be a real directory.
Missing/invalid files fail before agent invocation. The software-change example
requires `IMPLEMENT.md` and `REVIEW.md` beside its `workflow.yaml`. A `README.md`
is included only when explicitly listed. Report workspaces start empty, so report
steps have no repository instruction files unless supplied there separately.

Fresh invocations reread retained instruction files. Recovery from an accepted
answer or completion receipt does not rerun the agent. Commit/push failures
retry their own phase without starting another agent session.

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
| Proposed commit message | 8192 bytes, nonblank UTF-8 without NUL |

An oversized structured result is an error; report content is stored as an
artifact rather than embedded in the step result. No job input raises these
application limits.
