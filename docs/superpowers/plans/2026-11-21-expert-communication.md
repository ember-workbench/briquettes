# Expert Communication Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans for native execution, or superpowers:subagent-driven-development if the user chooses delegation. Steps use checkbox syntax for tracking.

**Goal:** Let the foreman converse with researcher, spec, implement, and review using the same durable send/read pattern as triage.

**Architecture:** Dedicated MCP tool pairs translate to shared expert messaging operations. Each work item freezes all configured expert bindings and retains one continuing session per expert. Kagent owns execution and answers; the foreman polls selected responses.

**Tech Stack:** Go, native MCP SDK, Temporal SDK, official kagent/A2A clients, YAML, Kustomize.

**Spec:** [Approved design](../specs/2026-11-21-expert-communication-design.md).

## Global Constraints

- This is a communication milestone: experts work only from foreman-supplied context.
- Retain foreman polling; no pushed responses, background notifications, or lifecycle-worker consolidation.
- Keep dedicated external tools, free-form answers, existing statuses/limits, and explicit work-item completion.
- Do not add compatibility modes for superseded configuration or workflow inputs.
- Default verification requires no models, cluster, or external services.
- Repository access, code execution, external integrations, artifact storage, approval gates, JWT hardening, and uncertain-send reconciliation are excluded.
- Preserve applicable Warp notices. Do not present an authored researcher prompt as a copied Warp prompt.
- No cluster or secret-store access. Homelab edits require filesystem approval because that checkout is outside the writable roots.

## Review Focus

1. An ID absent from the selected expert on the caller's item must fail before remote I/O. Overlapping native IDs resolve within the selected expert's frozen target and session (Task 2).
2. Changing deployment configuration after creation must not redirect sends or reads for any expert (Task 2).
3. Overlapping first sends must not create two sessions for the same expert; separate experts must retain separate references (Tasks 1–2).
4. Missing identity, missing item, completed-item sends, and invalid arguments must fail before dispatch for every tool pair (Tasks 1–2).
5. Rendered agent definitions must expose all fourteen Briquettes tools only to the foreman, and all six prompt copies must match their recorded source revision (Task 4).

## Files and responsibilities

- Replace `internal/triage/` with `internal/experts/`: shared message/response contracts, role constants, validation, and tests.
- Modify `internal/config/config.go`, `config_test.go`, and `config/briquettes.yaml`: explicit bindings for all five experts.
- Modify `internal/coordination/{workitem.go,client.go,workitems_client.go}` and existing tests: shared dispatch, frozen binding lookup, exact response routing.
- Modify `internal/workitems/model.go`: remove the triage-specific role constant in favor of the owning experts package.
- Modify `internal/kagent/client.go` and tests: use shared expert status constants; preserve protocol behavior.
- Modify `internal/mcpserver/{server.go,tools.go,schemas.go,server_test.go}` and authored schemas: dedicated tools over shared operations.
- Modify `tests/integration/{messaging_tools_test.go,messaging_smoke_test.go}`: all-expert transport coverage and updated smoke contracts; reuse `memory_temporal_test.go`.
- Create `config/agents/{researcher,spec,implement,review}.md`; modify `foreman.md`.
- Update README and existing architecture, contract, event, development, and recovery guides.
- Modify homelab's `apps/base/briquettes/`: runtime bindings, new agent directories, foreman allowlist, prompt copies, and relevant guides.
- Leave OpenAPI and generated REST code unchanged: the existing experts map already represents all roles and no REST contract change is proposed.

### Task 1: Shared expert contracts and durable routing

**Interfaces:**

- `experts.Role` is a string type with constants `Triage`, `Researcher`, `Spec`, `Implement`, and `Review`, whose values are `triage`, `researcher`, `spec`, `implement`, and `review`.
- `experts.Roles() []Role` returns those roles in that fixed order; `experts.ValidRole(Role) bool` validates membership.
- Move `MessageRequest`, `MessageResponse`, `ResponseRequest`, `Response`, limits, status constants, `ValidateMessage`, and `ValidateResponse` from triage to experts without changing their wire fields or values.
- `config.Config.Experts map[experts.Role]config.AgentRef` replaces `Triage`; YAML uses `experts:` with all five role keys. Unknown/missing roles and malformed bindings fail loading.
- `WorkItemInput.Experts map[experts.Role]config.AgentRef` replaces `Triage`; copy the configured bindings at creation.
- `Service.SendExpertMessage(context.Context, experts.Role, experts.MessageRequest, workitems.Attribution) (experts.MessageResponse, error)` and `Service.GetExpertResponse(context.Context, experts.Role, experts.ResponseRequest, workitems.Attribution) (experts.Response, error)` replace the triage-specific application methods.
- Internal workflow Update `send_expert_message` receives role, message, caller, and message ID; query `expert_binding` accepts role and returns the frozen binding. Update test transports to forward query arguments.

- [x] Write failing configuration tests for five valid bindings, each missing role, unknown roles, malformed targets, and rejected old top-level `triage` configuration. Run `go test ./internal/config` and observe failures.
- [x] Implement shared contracts and validated configuration. Update the checked-in runtime config and existing consumers/tests to use the shared types.
- [x] Extend workflow tests to send two messages to each expert and assert distinct expert sessions, same-role reuse, recorded references before Update return, and unchanged message content. Assert unknown roles fail without an activity call.
- [x] Run the focused workflow tests and observe failure before implementing shared Update dispatch and frozen binding queries.
- [x] Implement shared dispatch/retrieval; preserve the existing workflow mutex, activity timeout options, single dispatch attempt, completion behavior, and current work-item shape. Log expert identity with message acceptance.
- [x] Retain the existing overlapping-send regression with the new Update arguments. Add a completed-item send regression and verify no activity runs.
- [x] Run `go test ./internal/config ./internal/experts ./internal/coordination ./internal/kagent` and confirm all pass.
- [x] Commit the cohesive contract/routing change as `feat(messaging): route work-item conversations to all experts` after downstream consumers compile.

### Task 2: Dedicated MCP tools and all-expert integration

**Interfaces:**

- MCP's consumer interface exposes Task 1's two shared application methods, plus the existing four work-item operations.
- Dedicated tool pairs are `br_send_triage_message`/`br_get_triage_response`, `br_send_research_message`/`br_get_research_response`, `br_send_spec_message`/`br_get_spec_response`, `br_send_implement_message`/`br_get_implement_response`, and `br_send_review_message`/`br_get_review_response`.
- Every send accepts only `message`; every read accepts only `response_id`. Each tool has a separate authored input schema, with the existing limits and `additionalProperties: false`.
- Define the tool/role mapping once in the MCP package; registration uses shared handlers while each description explains that expert's purpose and the existing acceptance/polling semantics.

- [x] Extend transport tests to assert exactly fourteen tool names, generated output schemas, strict input schemas, and correct role translation for all five pairs. Cover malformed inputs and required caller identity for every pair. Run `go test ./internal/mcpserver` and observe failures.
- [x] Add the eight schema files and register all dedicated tools over shared operations; retain existing work-item tools.
- [x] Extend the local A2A fixture to route by expert target, without assuming a task ID is globally unique across agents. Reuse the existing MCP and Temporal fixtures.
- [x] Add `TestForemanAllExpertConversations`: create one item, message each expert, assert pending then completed ordinary text, follow up in each original session, and retrieve the original answer after newer messages. Rebuild the application layer over the same workflow state before the follow-ups.
- [x] Assert wrong-expert and other-item response reads fail before remote retrieval; absent-item and completed-item sends do not dispatch. Change all current config targets after creation and verify both send and read still use the original targets.
- [x] Run `go test ./internal/mcpserver ./tests/integration` and observe the new regressions fail before completing routing/transport implementation; then confirm all pass.
- [x] Update the opt-in Temporal smoke to the new contracts without adding a live-service requirement. Run `scripts/ci-go.sh` and `go build -o bin/briquettes ./cmd/api`; confirm success.
- [x] Commit as `feat(mcp): add dedicated researcher spec implement and review tools`.

### Task 3: Initial identities and communication documentation

**Interfaces:** Canonical identities remain plain files in `config/agents/`; tool descriptions own detailed invocation instructions. No runtime prompt embedding or new skill system is required for deployment-only prompts.

- [x] Read the saved Warp spec, implement, and review prompts as reference, then author bounded Briquettes adaptations with applicable license notices. Author researcher independently; it answers bounded questions from supplied evidence and identifies unavailable sources.
- [x] Give every new expert role ownership, useful answer expectations, question relay through the foreman, follow-up continuity, and explicit honesty about unavailable capabilities. No expert directly talks to another expert or mutates work items.
- [x] Update the foreman prompt with all five experts' purposes, flexible routing, follow-up reuse, and polling until a response resolves. Preserve user communication, uncertain-send handling, and explicit completion responsibilities.
- [x] Update README's configuration instructions/tool matrix, architecture's package/coordination description, and the existing contract, event, development, and recovery guides to cover all five experts. Explain that prompts and messaging do not grant repository access or execution capabilities.
- [x] Inspect the prompt/tool/docs set together for naming consistency, unsupported capability claims, and accidental instructions to create issues, branches, or PRs. Run `rg -n 'triage|research|spec|implement|review' README.md config internal docs/how-it-works.md docs/workflow-contract.md docs/events.md docs/development.md docs/operations/storage-and-recovery.md` to inspect remaining role-specific language in context.
- [x] Commit as `feat(agents): add communication-only expert identities`; record its full revision for homelab prompt annotations.

### Task 4: Homelab agent definitions and final verification

**Interfaces:** Existing `api.kagent.dev/v1alpha3` Agent/AgentTemplate/Harness resources and prompt ConfigMaps remain the deployment mechanism. Add directories named `researcher`, `spec`, `implement`, and `review` beneath `apps/base/briquettes/kagent/`.

- [x] Follow homelab's AGENTS.md: fetch and branch from updated main using `feat/expert-communication`; preserve unrelated `.DS_Store` files. Obtain filesystem approval for writes outside the current writable roots at execution time.
- [x] Add each agent's `agent.yaml`, `template.yaml`, `harness.yaml`, `kustomization.yaml`, and `prompt.md` using triage's established resource structure. Reuse triage's configured model and harness settings for these communication-only experts; keep those values in manifests rather than documentation. Set each expert template's `tools: []`.
- [x] Add the four directories to the kagent Kustomization. Extend the foreman allowlist to all fourteen tools and update its description. Preserve existing models, pool counts, namespace, endpoint, and egress references.
- [x] Update homelab `briquettes.yaml` to the five-role `experts` config. Copy all six canonical prompts and record their application source paths and exact committed source revision in ConfigMap annotations.
- [x] Correct the stale kagent README, which still describes the superseded triage-owned creation/result contract. Update application documentation to link to authoritative bindings and manifests.
- [x] Run `kustomize build apps/base/briquettes` locally in homelab. Check rendered local references, six agents/templates/harnesses, foreman-only MCP tool exposure, and prompt equality against the annotated application revision. Use the repository's applicable local schema validation; never contact a cluster.
- [x] Run final application `scripts/ci-go.sh`, `go build -o bin/briquettes ./cmd/api`, `go generate ./api`, and `git diff --exit-code -- api pkg/briquettesapi`; generation must produce no changes. Run the required independent whole-change review using the selected execution workflow, address material findings, and rerun affected checks.
- [x] Commit homelab as `feat(briquettes): configure all expert conversations`. Report both checkout changes and verification, distinguishing prepared configuration from deployment and live-model validation. Do not deploy.

## Plan self-review

The tasks cover all approved identities, all tool pairs, shared routing, frozen
bindings, polling, separate continuing sessions, documentation, and runnable
homelab definitions. Task 2 pins cross-expert isolation, old-answer selection,
configuration changes, and reconstructed application routing. Task 4 verifies
deployment tool exposure and exact prompt provenance. REST, security, execution,
and notification changes remain excluded.

Recommended execution is native: the routing, tool, and fixture changes share
interfaces, and this is a focused extension of an existing tested flow.

## Execution outcome

Briquettes routing, dedicated tools, initial prompts, and homelab definitions are
implemented on `feat/expert-communication` in their respective repositories.
The independent review confirmed scoped native response IDs and the homelab
render, allowlists, and prompt provenance. Its configuration finding received a
failing regression before resource-name validation was corrected.

The native response ID contract is preserved: a handle is scoped to its expert
tool and owning item. When two experts own the same native ID, each read tool
retrieves its own expert's task. The original unconditional wrong-tool rejection
wording was corrected rather than introducing a new application response ID.

Local schema verification uses the existing cached Kubernetes/Flux schemas and
repository skip list with Briquettes's pinned JSON Schema library; the Flux Schema
CLI itself is not installed. No cluster, secret-store, or live-model checks were
performed. The optional real-Temporal smoke remains opt-in.
