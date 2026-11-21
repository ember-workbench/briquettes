# Shared Sandbox Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let the foreman request a sandbox, coordinate experts authoring Markdown in the demo repository, and obtain a pushed branch without creating a PR.

**Architecture:** Extend the existing work-item workflow with on-demand preparation and an outcome message to its foreman session. Briquettes brokers file/process tools to one shared sandbox, selected by repository configuration and resolved from recorded expert sessions. Use kagent's existing lifecycle/process APIs and the existing Git gateway.

**Tech Stack:** Go, Temporal Go SDK, native MCP, pinned kagent v1.0.0 clients, generated OpenAPI contracts, homelab Kustomize/Helm source configuration.

**Spec:** [Shared sandbox design](../specs/2026-11-21-shared-sandbox-design.md). Read it alongside the [pinned-source research](../../research/2026-11-21-kagent-sandboxes.md).

## Global Constraints

- Use **sandbox** consistently. One on-demand sandbox per work item; no creation on `br_create_work_item`.
- `br_request_sandbox()` accepts no arguments; repository configuration freezes `sandbox.namespace` and `sandbox.template` at work-item creation.
- All recorded experts may share the sandbox concurrently. No writer locks, role permission matrix, process ownership registry, or environment selectors.
- No raw work-item/sandbox IDs in expert sandbox inputs. Process handles and output offsets remain explicit.
- Clone runs inside the sandbox at `/data/workspace/repository`. All relative expert paths and default command working directories resolve there.
- Push a non-base branch; no PR creation, merge, automatic publication, or mandatory expert order.
- Use published digest-pinned sandbox-guest initially. Git credentials stay at the existing agentgateway Git proxy; the shared-origin egress limitation is accepted.
- Named operational constants, bounded I/O, propagated contexts, narrow consumer-owned interfaces, and provider-independent application contracts are mandatory.
- Preparation deadline ten minutes; lifecycle attempt two minutes; clone start thirty seconds; notification delivery two minutes. Do not inherit expert sends' thirty-second activity timeout for sandbox creation.
- Retries must respect kagent's lifecycle contract. Clone start has one attempt; ambiguous command/continuation sends are not repeated automatically.
- Keep the present caller-attribution/authentication boundary; do not claim a new security guarantee. No cluster or secret-store access during implementation.

## Review Focus

1. A first expert tool call may arrive before its message-send activity returns: record the session before dispatch (Tasks 2, 4).
2. A lost clone-start or continuation-send response must not cause duplicate commands/foreman turns on retry or worker recovery (Tasks 2–3).
3. Completion can race preparation or notification; no new work/notice should start after completion, and active work must remain bounded (Task 3).
4. Native expiration or a lost clone process during preparation must fail readiness; a missing selected process handle must return an error (Tasks 3–4).
5. Multiple experts and unrelated items can have identical process IDs; always resolve the item's sandbox first, with no global fallback (Tasks 4–5).

## Files and responsibilities

- `internal/sandboxes/{model.go,validation.go}`: domain states, preparation summary, bounded process/file input/output contracts and constants; new package comment/GoDoc.
- `internal/sandboxes/service.go`: scoped application operations and narrow runtime/resolver consumer interfaces; no generated provider types.
- `internal/config/{config.go,config_test.go}`, `config/briquettes.yaml`: optional per-repository template binding and validation.
- `internal/workitems/model.go`, `api/openapi.yaml`, generated `pkg/briquettesapi/`: public optional `workitems.Sandbox` summary; keep provider references private. The workitems package must not import the sandbox service package.
- `internal/kagent/{client.go,sandbox.go,conversations.go}` and beside-module wire tests: official API sandbox/process adapters, explicit expert session creation, foreman continuation.
- `internal/coordination/{workitem.go,workitems_client.go,client.go,sandbox.go,sandbox_activities.go}` and tests: frozen binding, durable preparation, routing, notification and lifecycle integration.
- `internal/coordination/prompts/sandbox-{ready,failed}.txt`: embedded notification copy with request-specific data supplied separately.
- `internal/mcpserver/{server.go,tools.go,sandbox_tools.go,schemas.go}` and eight authored input schemas: one foreman request plus seven expert tools.
- `cmd/api/main.go`: client/service construction, registration and resource closure.
- `tests/integration/{sandbox_tools_test.go,memory_temporal_test.go}` and existing messaging/ownership fixtures: real application composition with substituted external transports.
- Existing README and owning architecture/contract/event/recovery/development guides: resulting behavior and limits.
- Homelab `apps/base/briquettes/{briquettes.yaml,kagent/}` and `apps/base/kagent/release.yaml`: template, guest digest, egress, tool bindings and revision-recorded prompt copies. Do not change the gateway routes.

### Task 1: Define the sandbox contract and frozen configuration

**Interfaces:** `config.SandboxTemplateRef{Namespace, Template string}`; `RepositoryConfig.Sandbox *SandboxTemplateRef`; `WorkItemInput.SandboxTemplate *config.SandboxTemplateRef`. Add `workitems.WorkItem.Sandbox *workitems.Sandbox`, where `Sandbox` contains `Status string`, optional `ExpiresAt *time.Time`, and optional bounded `Error string`. Sandbox state constants live in `internal/sandboxes`; workitems stores the projection without importing that package, avoiding a service/model import cycle. `sandboxes.RequestResponse` has `Status` and optional `Error`. State values are `preparing`, `ready`, `failed`; absence means never requested. Live `br_get_sandbox` may additionally report `expired` without background state mirroring.

- [x] Add failing config tests for a valid template pair, omitted binding, partial/invalid bindings, unknown fields, and a frozen binding unaffected by later config edits. Preserve conversation-only repository use.
- [x] Run `go test ./internal/config ./internal/coordination` and observe the new contract tests fail.
- [x] Define the domain models and constants; extend validated repository configuration and freeze its binding in `CreateWorkItem`. Do not add it to public repository fields or alter work-item creation identity.
- [x] Define optional `sandbox` summary in `api/openapi.yaml` first; run `go generate ./api` and use generated types without editing output.
- [x] Add read-wire tests for absent/preparing/ready/failed summaries and expiration/error fields. Run `go test ./internal/config ./internal/workitems ./internal/server` and confirm success.
- [x] Commit as `feat(sandbox): define repository bindings and preparation state`.

### Task 2: Add kagent sandbox and continuing-session adapters

**Interfaces:** Extend the existing remote boundary with `CreateExpertSession(context.Context, config.AgentRef, string) (string, error)` and `NotifyConversation(context.Context, ConversationNotice) (kagent.TaskRef, error)`, where `ConversationNotice` contains `WorkItemID`, `SessionID`, `MessageID`, `Message`. Define sandbox `CreateRequest{RequestID, Namespace, Template string}`, `RuntimeSandbox{ID, State, Operation string; ExpiresAt time.Time}`, `Process{ID, State string; ExitCode *int32}` and file/process argument/result contracts in `internal/sandboxes/model.go`. The sandbox runtime consumer interface uses domain contracts: `Create`, `Get`, `StartProcess`, `GetProcess`, `ReadOutputs`, `ObserveProcess`, `KillProcess`, `ReadFile`, `WriteFile`; every method takes `context.Context`, and instance operations take the resolved sandbox ID internally. `ObserveProcess` returns process completion while consuming bounded output, and never starts commands.

- [x] Add local gRPC/A2A wire tests asserting stable lifecycle request identity, sandbox metadata, streamed output/exit, bounded reads/writes, context cancellation, and no implicit process-start retry. Reuse the pinned official services and current wire-server patterns.
- [x] Add session tests: idempotent `CreateSession` uses the requested agent; `ForSession` targets the existing foreman and sends with immediate-return semantics; wrong/changed session references fail. Verify no callback registration and no accidental new conversation.
- [x] Run `go test ./internal/kagent` and observe failure before implementing adapters.
- [x] Construct an owned official `APIClientSet` alongside the gateway client, using the same configured controller endpoint and caller identity. Use its sandbox APIs and `A2A.ForSession` rather than reimplementing routing. Preserve existing expert send/read behavior and resource closure.
- [x] Classify errors structurally: lifecycle transient/rejected, proven-unaccepted continuation, and uncertain external outcome. Only explicit upstream not-accepted metadata permits continuation retries; arbitrary `ABORTED` or transport errors do not. Test all three classes.
- [x] Update first expert dispatch to create and record its session before sending a message; derive a stable creation request from item/role. Preserve the workflow mutex, separate per-expert sessions and same-session follow-ups. Existing mocked remotes/fixtures must implement the new narrow operations.
- [x] Run `go test ./internal/kagent ./internal/coordination ./tests/integration` and confirm success. Commit as `feat(kagent): support sandbox operations and session continuations`.

### Task 3: Prepare the sandbox durably and notify the foreman

**Interfaces:** `Service.RequestSandbox(context.Context, workitems.Attribution) (sandboxes.RequestResponse, error)` resolves the owning foreman item and submits Update `request_sandbox`. A private workflow query `sandbox_binding` returns the sandbox provider reference only for application use. Register named activities `CreateSandbox`, `StartSandboxClone`, `ObserveSandboxClone`, and `NotifySandboxOutcome`. Preparation retains request ID, provider reference, clone process reference, outcome, and notification delivery separately from the public summary.

- [x] Add SDK in-memory tests proving creation alone has no sandbox effects; request returns while preparation is blocked; duplicate/overlapping requests share one preparation; absent template, wrong owner and completed item fail before I/O.
- [x] Add failure tests: retryable create reuses identical request; pending operation is not ready; lost clone-start response launches once; retained process observation reconnects without recloning; clone nonzero exit, expiry and registry loss become bounded failure results. Add named timeout options rather than reusing expert dispatch defaults.
- [x] Run `go test ./internal/coordination` and observe failure before implementing the Update and workflow coroutine. Record status before scheduling external activities; do not hold the message mutex over preparation.
- [x] Implement create, argv-based clone start and stream observation as separate activities with the spec's retry policies/deadlines. Set `GIT_TERMINAL_PROMPT=0`. Only exit zero marks the checkout ready; keep creation/clone identifiers private and errors bounded.
- [x] Add notification tests: status is recorded before dispatch; existing foreman session receives the correct ready/failed template; busy/proven-unaccepted sends retry with virtual-time backoff; ambiguous sends and lost activity completion do not dispatch a second message; accepted references are retained on replay.
- [x] Embed the two notification files and implement outcome delivery. Readiness remains true if its notification fails; retain and log delivery failure separately. Use a stable message ID for correlation, without asserting continuation deduplication.
- [x] Add completion-race tests before and after each preparation activity and notification acceptance. Stop initiating new work after completion and wait for active bounded preparation/notification activities before closing. Native TTL owns cleanup; repeated failed requests do not recreate/reclone.
- [x] Run `go test ./internal/coordination ./internal/kagent` and confirm success. Commit as `feat(sandbox): prepare repository checkout and notify foreman`.

### Task 4: Expose shared sandbox tools to expert sessions

**Interfaces:** `sandboxes.Service` consumes a narrow resolver returning the ready sandbox ID and checkout path from `workitems.Attribution`; domain inputs never contain that ID. The coordinator implements `ResolveExpertSandbox(context.Context, workitems.Attribution) (sandboxes.Binding, error)`, where `Binding{SandboxID, CheckoutPath string}` is internal application data. Reuse retained-item discovery to match exactly one recorded expert session; absence may be transient visibility unavailability, ambiguity is an error. Reject closed items and never select a default sandbox. Public tool inputs/outputs follow the design table; one strict authored schema per tool.

- [x] Add resolver tests for two experts sharing one sandbox, unrelated/absent/ambiguous session membership, closed item, preparing/failed sandbox, and rebuilt application objects using the same Temporal state. Add the first-message regression: an expert tool call during message dispatch resolves the already-recorded session.
- [x] Add sandbox service tests for live expiration, default checkout paths, argv/env preservation, bounded files/output, offset continuation, and identical native process handles in two sandboxes. Assert failure paths do no guest I/O. Starting/killing processes uses the resolved sandbox, without a per-expert process ownership registry.
- [x] Run `go test ./internal/sandboxes ./internal/coordination` and observe failures before implementing routing and the application service.
- [x] Add the eight authored schemas and handlers: foreman `br_request_sandbox`; expert `br_get_sandbox`, `br_read_sandbox_file`, `br_write_sandbox_file`, `br_start_sandbox_process`, `br_get_sandbox_process`, `br_read_sandbox_outputs`, `br_kill_sandbox_process`. `br_get_sandbox` resolves recorded expert membership even while preparing/failed; guest operations require readiness and an unexpired live sandbox.
- [x] Add MCP contract tests for strict argument-free request/status tools, rejection of raw item/sandbox IDs, generated outputs, missing caller identity, domain limits, and correct file/process error translation. Text file reads return numbered pages; unsupported image/binary content is explicit rather than silently decoded.
- [x] Build dependencies in `cmd/api/main.go`, preserving connection ownership and shutdown. Ensure no expert guest tool starts a sandbox implicitly.
- [x] Run `go test ./internal/sandboxes ./internal/coordination ./internal/mcpserver ./cmd/api` and confirm success. Commit as `feat(mcp): expose shared sandbox file and process tools`.

### Task 5: Verify expert coordination and update identities/guides

**Interfaces:** Add `tests/integration/sandbox_tools_test.go` using the existing in-memory Temporal lifecycle and local kagent service fixtures. Foreman alone requests preparation; experts use their own session identities with automatically resolved sandbox context. Expert messaging continues to use its existing send/read tools.

- [x] Add a composed test: foreman creates item and requests preparation; readiness enters its original session; spec writes Markdown, another expert reads/revises it, and review inspects the same files. Assert every guest operation routes to one sandbox and every expert retains its own conversation.
- [x] Send representative agent-supplied branch/commit/push argv through the generic process tool to a fake guest; assert forwarding, checkout defaults and the configured clone remote. Do not introduce a Briquettes Git command builder or hard-coded publication pipeline. Prompts instruct use of a non-base branch; the live acceptance run establishes actual model behavior and push success. Default tests make no GitHub writes.
- [x] Add composed regressions for two unrelated items with equal process handles, a tool call during initial expert dispatch, caller cancellation after accepted preparation, config changes after item creation, and completed-item tool rejection. Extend the fixture for new queries/activities rather than introducing a parallel test harness.
- [x] Run `go test ./tests/integration` and observe new coverage fail before completing the application wiring; then confirm success.
- [x] Update canonical foreman/expert prompts: on-demand sandbox, asynchronous outcome message, honest tool capabilities, optional spec authoring, Git push without PR, and unchanged expert-result polling. The foreman directs work and coordinates experts; tools supply capabilities without adding a separate collaboration protocol to expert prompts. No mandatory stage sequence or exclusive writer assumption.
- [x] Update README and the existing architecture, tool contract, events, recovery and development guides. Document auth/visibility limits, TTL, notification uncertainty, clone-start uncertainty and broad shared-origin egress. Keep endpoint/image configuration in source manifests.
- [x] Run `scripts/ci-go.sh`, `go build -o bin/briquettes ./cmd/api`, and `go generate ./api`; check `git diff --exit-code -- api pkg/briquettesapi` after committing intended generated changes. Commit as `feat(agents): coordinate shared sandbox document contributions` and record its revision for prompt provenance.

### Task 6: Prepare homelab configuration and a manual acceptance run

**Interfaces:** No gateway route changes. Add `apps/base/briquettes/kagent/sandbox/{template.yaml,kustomization.yaml}` and `kagent/egress/sandbox.yaml`; include them in the owning Kustomizations. The local repository `sandbox` binding must match the rendered SandboxTemplate. All namespace-local references use the existing Briquettes pool/snapshot conventions.

- [x] Follow homelab AGENTS.md: preserve unrelated files, fetch and branch from updated main using `feat/shared-sandbox`. Do not run cluster commands or inspect secrets.
- [x] Configure the release-matching verified digest under `config.sandboxes.guestImage` in the kagent release and use it as template tools image. Set non-secret Git author identity in template env. Keep existing native default TTL and worker selection.
- [x] Change homelab Briquettes's configured repository to the demo Git-proxy URL and add its sandbox template binding. Add egress for the existing gateway origin with no injected GitHub credentials or special Actor grant required for the permissive Git route. Reuse the existing gateway policy if its resource scope is appropriate; otherwise create the sandbox-specific policy file above.
- [x] Bind `br_request_sandbox` only to the foreman and the seven guest/status tools to each expert, using the existing Briquettes RemoteMCPServer. Copy the six canonical prompts with exact source-revision annotations. Do not expose native kagent owner credentials/tools directly to experts.
- [x] Run `kustomize build apps/base/briquettes` in homelab and its applicable local schema checks. Verify rendered template refs, guest digest, tool allowlists, prompt provenance, Git author configuration and egress origin. Keep preparation-versus-deployment reporting explicit.
- [x] Write an opt-in acceptance procedure in the existing development guide: after separately authorized deployment, request a Markdown contribution via foreman, observe sandbox readiness, let useful experts coordinate and inspect their resulting diff, push a new semantic branch, and report its name/commit. No PR/merge. Verify the initial image/permissions and credential-free proxy clone/push as part of this live run, not as assumed results.
- [x] Obtain the selected execution workflow's final independent review, address findings, and rerun only affected checks. Commit homelab changes as `feat(briquettes): configure shared demo sandbox`. Do not deploy or run live tests without the required cluster permission.

## Self-review and handoff

This plan covers the requested Markdown/spec coordination and pushed branch,
not merely sandbox preparation. It preserves deferred PR creation, access
hardening, writer locks, expert webhooks, dedicated Git routing and automatic
sandbox recovery. Preparation, tool routing, and notification failure behavior
have separate tests and do not promise exactly-once external execution.

Builder choices include internal helper factoring, retry backoff values within
the pinned deadlines, and test fixture organization. Significant defaults to
review are the published guest image as tools image, one sandbox per item,
retained-item scanning for expert lookup, and explicit failure on uncertain
clone/notification dispatch instead of an automatic repair framework.

Recommended execution: native, since the workflow, routing and adapter tasks
share contracts closely. The design was approved in conversation and implemented using native execution.
Deployment and live acceptance remain separate authorized operations.

The independent builder check found no blocking design questions. Its scope
clarification is incorporated in Task 5: agents construct Git commands through
the generic process tool; Briquettes does not gain a separate Git publication layer.


## Execution outcome

Implemented on `feat/shared-sandbox` in Briquettes and in the separate homelab
worktree `/Users/example/.codex/worktrees/shared-sandbox/homelab`. Briquettes's functional
changes end at `32a480e`; homelab configuration is committed as `b8382e7`.
The other agent's homelab checkout was not modified. Nothing was pushed, merged,
deployed, or tested against a connected cluster or GitHub repository.

Verification passed: `scripts/ci-go.sh` (vet, all tests, race), application build,
`go mod tidy -diff`, reproducible OpenAPI generation, local homelab Kustomize
rendering, 13 resource-schema checks including the pinned SandboxTemplate CRD,
exact six-agent prompt provenance/tool bindings, and repository/template binding
loading. Existing explicit CRD exceptions account for the other 29 resources.
Registry metadata confirms the immutable published guest image is version 1.0.0
for the supported architectures, including Bash/Git/CA certificates. This does
not prove live guest permissions, actual Git push, or model coordination; the
manual acceptance procedure remains to be run after authorized deployment.

The independent review's timeout, output-envelope, completion/admission races,
expired readiness and unclear clone-start timeout findings were fixed with
failing regressions followed by passing checks. Lifecycle API calls have their
own two-minute transport budget and a bounded 16 MiB wire envelope for the
guest's output records; agent output pages remain 1 MiB.

Decisions recorded during execution:

- The user selected the current Briquettes checkout on a feature branch, and a
  separate homelab worktree from fetched remote main. The other checkout stays
  untouched; both feature branches remain available for integration.
- MCP request envelopes are bounded to 2 MiB so the advertised 1 MiB decoded file
  can fit with base64/JSON overhead. REST and expert-message limits stay unchanged.
- Completed clone handles are not permanent health probes: upstream can evict
  them while files remain usable. Losing the clone during preparation fails that
  preparation; a missing selected handle fails that operation. No repair or new
  health framework was introduced.
- Live sandbox startup, clone/push and foreman delivery remain unverified until
  separately authorized runtime checks. Protocol tests and rendering are the
  limits of the current evidence.

Deferred minor from review: text/binary detection initially sniffs 512 bytes,
so binary bytes after a text prefix can be returned as text. No full-file
classification framework was added to this Markdown increment.
