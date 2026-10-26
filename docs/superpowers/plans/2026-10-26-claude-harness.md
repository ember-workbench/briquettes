# Claude Harness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans for native execution or superpowers:subagent-driven-development if selected by the user. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run configured Claude Code through the existing gateway and render Codex/Claude through one normalized event contract, starting with empty history.

**Architecture:** Preserve workflow runtime snapshots and the native CLI boundary. Generate Claude settings per invocation, normalize both providers into typed shared payloads, and use an ordered migration to discard previous history. The dashboard renders only the common contract.

**Tech Stack:** Go, Claude Code 2.1.287, Codex 0.162.1, PostgreSQL 17, golang-migrate, generated OpenAPI types, JavaScript node:test.

**Spec:** `docs/superpowers/specs/2026-10-26-claude-harness-design.md`

## Global Constraints

- Work on regular branch `feat/claude-harness`; no worktree.
- Existing gateway works: Claude base URL is `https://service-01.example.invalid/llm/ollama`, with placeholder `ANTHROPIC_AUTH_TOKEN=ollama` and empty `ANTHROPIC_API_KEY`.
- Rename catalog provider `gateway` to `codex`; add `claude`. Default workers remain Codex.
- Frozen settings win over legacy environment/native settings; snapshots contain credential references only.
- Claude supports omitted effort or low/medium/high/xhigh. Reject none/minimal for Claude rather than silently translating them.
- Use our own transformers; no agentexec or other parser dependency.
- Normalized payloads deliberately break compatibility. No legacy payload reader, historical repair, or automatic replay.
- Add migration 000004; do not alter earlier migrations or run migrations against the deployed database.
- Preserve process cancellation, bounded memory, private session files, and telemetry failure isolation.

## Review Focus

- Empty MCP selection must disable discovery, including checkout/native configuration.
- Schema-specific CLI output must return terminal structured_output without treating other JSON records as a successful result.
- Tool IDs and multi-block messages must survive normalization; large JSON integers must not pass through float64.
- Terminal usage must not be added to per-message counters; missing values stay unknown.
- The one-off reset must reset collection cutoff and preserve publication cursors; rely on the existing migration briquettes and PostgreSQL suite rather than permanent reset-test scaffolding.

## Task 1: Shared normalized payloads and provider-independent dashboard

**Files:** Create `internal/history/agent_payloads.go` and `internal/history/agent_payloads_test.go`; modify `internal/history/codex_transform.go`, `internal/history/transform_test.go`, `internal/dashboard/static/output.mjs`, `internal/dashboard/state.test.mjs`, `internal/dashboard/render.test.mjs`; create `internal/dashboard/output.test.mjs`.

**Interfaces:** Retain `Event.Type` and `Event.Payload`. Define exported category payload types with a shared `{item: ...}` wrapper for item events. Existing stable `item.id` remains the display identity. Types must be usable by both transformers, without provider fields in dashboard-facing payloads.

Canonical items: messages/reasoning have `id,text`; commands have `id,command,output,exit_code,status`; file changes have `id,changes,status` with changes `path,kind`; tools have `id,name,input,output,is_error,status`; searches have `id,query`; plans have `id,items` with entries `text,completed`. Tool input/output are json.RawMessage and can retain structured values. Error events use `{message: string}`. Usage keeps the existing UsageReport contract. Tool display names join Codex server/tool as `server/tool` and preserve Claude native tool names. Do not put the raw provider envelope in normalized payloads: originals already exist separately.

- [ ] Write tests asserting exact canonical payloads for Codex message, command, files, MCP tool, reasoning, search, plan and errors; assert tool input integer `9007199254740993` remains exact. Add same-payload/different-source frontend tests and item-phase replacement tests.
- [ ] Run `go test ./internal/history` and `node --test internal/dashboard/output.test.mjs internal/dashboard/state.test.mjs internal/dashboard/render.test.mjs`; verify assertions fail because the old payload shape/source gate remains.
- [ ] Implement canonical types and Codex translation, increment the Codex transformer version, and update dashboard extraction to the common schema. Recognize both agent sources without provider-specific payload branches. Keep worker prompt rendering and original-source inspection.
- [ ] Run the same checks and all dashboard tests. Update synthetic fixture assertions to distinguish normalized data from immutable originals.
- [ ] Commit `refactor(history): normalize agent payloads across harnesses`.

## Task 2: Fresh-history migration

**Files:** Create `db/migrations/000004_reset_agent_history.up.sql` and `db/migrations/000004_reset_agent_history.down.sql`; modify `internal/migrations/schema.go`, `internal/migrations/schema_test.go`, and existing migration-version assertions in `internal/history/postgres` tests as required.

**Interfaces:** SchemaVersion becomes 4. The existing `migrations.Run(ctx, databaseURL, steps)` remains the sole migration entry point. Use disposable test databases only.

- [ ] Use the existing schema-compatibility and PostgreSQL tests. Do not retain dedicated reset fixtures or a historical-data upgrade test for this one-off development cleanup.
- [ ] Implement one transaction with explicit TRUNCATE targets: execution_events, source_processing, source_records, agent_sessions, activity_attempts, step_visits, collector_executions, executions, jobs. Update the singleton collector_state capture_start; preserve history_publication. The down migration documents irreversible data loss and performs no data restoration. Update schema compatibility checks.
- [ ] Run `go test ./internal/migrations ./internal/history/postgres` against disposable PostgreSQL. Existing tests apply all migrations and exercise subsequent ingestion/queries. No runtime repair hook or old-format code is introduced.
- [ ] Commit `feat(history)!: reset stored history for normalized payloads`.

## Task 3: Frozen Claude settings and provider configuration

**Files:** Modify `internal/agentconfig/validate.go`, `internal/harness/runtime_config.go`, `internal/harness/session.go`, `internal/harness/config.go`, `internal/harness/claude.go`, `config/factory.yaml`, `compose.yaml`; create `internal/harness/claude_config.go`, `internal/harness/claude_config_test.go`, `internal/agentconfig/claude_test.go`; update `internal/definition/agent_settings_test.go` and harness configuration tests.

**Interfaces:** Keep `agentconfig.Runtime` unchanged. `writeRuntimeConfig(dir string, runtime *agentconfig.Runtime) error` dispatches native generation by harness. The Claude helper owns JSON settings/MCP generation; configuredBriquettes owns request-local effective settings and credentials. Preserve Codex/mock behavior and legacy calls without runtime settings.

- [ ] Add resolution and activity validation tests accepting Claude with model `glm-5.3`, the frozen gateway provider, and omitted/low/medium/high/xhigh effort. Reject none/minimal after overrides. Assert the runtime remains detached from later catalog changes.
- [ ] Add fake-CLI invocation tests that inspect actual arguments, private files, and child environment: frozen model/URL/token override conflicting legacy values, ANTHROPIC_API_KEY is empty, selected MCP tools use `mcp__trollee__ListIssues`, referenced bearer credentials resolve privately, and `{}` selects no MCP servers even with checkout/native configuration present. Check reviewer built-ins exclude Write/Edit. Check missing referenced credentials fail before launch, parallel sessions remain independent, and secret values do not appear in the runtime/history context.
- [ ] Run `go test ./internal/agentconfig ./internal/definition ./internal/harness` and observe expected missing-support failures.
- [ ] Implement Claude harness validation, effort validation, isolated JSON generation, provider environment mapping, and explicit `--settings`, `--setting-sources`, `--mcp-config`, `--strict-mcp-config` arguments. Pass the model/effort explicitly from the frozen runtime; keep exactly one effective source per setting. Resolve MCP bearer values inside the private generated invocation configuration. Set allowed MCP tools alongside existing built-in permissions under dontAsk.
- [ ] Rename factory provider to `codex`, add `claude` referencing ANTHROPIC_AUTH_TOKEN, and supply its placeholder through Compose. Preserve legacy API-key authentication for old Claude invocations.
- [ ] Rerun tests and commit `feat(harness): translate frozen Claude runtime settings`.

## Task 4: Streaming Claude results and full history pipeline

**Files:** Modify `internal/harness/claude.go`, `internal/harness/config.go`, `internal/capture/session.go`, `cmd/worker/history.go`, `cmd/api/history.go`, `Dockerfile`, `api/openapi.yaml`, `internal/history/limits.go`, `internal/history/vocabulary.go`, `internal/history/record.go`; create `internal/harness/claude_stream_test.go`, `internal/history/claude_transform.go`, `internal/history/claude_transform_test.go`, `internal/history/testdata/claude-2.1.287.jsonl`; update capture, worker/API and dashboard-warning tests. Regenerate `pkg/factoryapi` through `go generate ./api`.

**Interfaces:** `ClaudeTransformer` implements `Version() int` and `Transform(context.Context, Record, []byte) (TransformResult, error)` using Task 1 payload types. Add source `claude`, format `claude.stream-json`, version `2.1.287`. Load Claude CLI version from CLAUDE_VERSION, matching the image ARG/ENV; do not report CODEX_VERSION for Claude.

- [ ] Establish a representative synthetic fixture against the official pinned Claude SDK/CLI output types, covering system init, assistant text/thinking/tool_use blocks, user tool_result blocks, successful structured result, usage and errors. Document fixture provenance in `internal/history/testdata/README.md`.
- [ ] Write failing fake-CLI tests for fragmented writes, long transcripts exceeding the old whole-response limit with a valid bounded terminal result, terminal structured_output, is_error, missing terminal result, malformed terminal JSON, stderr diagnostics, and cancellation. Assert `--output-format stream-json` and `--verbose`.
- [ ] Write failing transformer/capture tests for multiple blocks, shared tool_use IDs, structured/failed tool results, exact numeric input, unsupported records/versions versus malformed recognized records, raw-byte retention, and terminal session usage without per-message double counting. Assert nil counters remain unknown.
- [ ] Write API tests accepting Claude source records through the generated contract and publishing canonical payloads. Enable worker capture in its startup test; verify requested Claude model/provider/version provenance. Add a fixture-to-capture-to-processor integration test using the fake CLI and disposable persistence.
- [ ] Run `go test ./internal/harness ./internal/history ./internal/capture ./cmd/worker ./cmd/api ./internal/history/postgres` and observe expected failures.
- [ ] Implement a bounded incremental result reader, retaining only terminal-result data and current bounded line state while stdout continues to capture. Require a terminal result, preserve structured schema/error semantics, and drain output even when parsing fails.
- [ ] Implement Claude transformation into Task 1 payloads. Use CLI UUID plus block index for text/thinking IDs, tool_use ID for calls/results. Normalize complete assistant/user records without enabling partial-message copies. Emit authoritative terminal usage once. Non-display lifecycle records receive documented lifecycle events; unknown records remain unsupported. Keep original bytes in source storage.
- [ ] Add the OpenAPI enum first, regenerate wire code, extend source validation and API registration, enable capture, and expose/load Claude version metadata. Remove the unsupported Claude warning after pipeline tests pass.
- [ ] Run targeted Go and all dashboard tests; commit `feat(history): capture and normalize Claude execution events`.

## Task 5: Documentation, verification and review

**Files:** Update `README.md`, `docs/execution-history.md`, `docs/workflow-contract.md`, and tests/integration fixtures only where the provider/schema changes require them. Add a brief verification report under `docs/superpowers/verification/2026-10-26-claude-harness.md`.

- [ ] Document provider selection, required matching AGENT_BACKEND, `glm-5.3` example, supported effort settings, MCP selection and shared normalized payloads. Document the destructive reset, irreversible rollback, drained worker outboxes/stopped old API requirement, and coordinated frontend/backend deployment. No live database or cluster actions.
- [ ] Run `gofmt -l api cmd internal pkg tests/integration`, `go generate ./api` and a second generation/diff check, `node --test internal/dashboard/*.test.mjs`, `go test ./...`, race/vet checks and the repository CI/integration scripts where available. Use disposable DB/container resources; name unavailable checks and actual failures in the report.
- [ ] Use Superpowers requesting-code-review for a fresh review of the complete branch against the approved design and repo conventions. Address actionable findings with regression coverage, then rerun affected checks.
- [ ] Record evidence and commit `docs: document Claude execution and fresh-history rollout`.
- [ ] Use Superpowers verification-before-completion and finishing-a-development-branch. Report branch, checks, breaking contract and deployment reset. Do not deploy, merge or push without the user's instruction.
