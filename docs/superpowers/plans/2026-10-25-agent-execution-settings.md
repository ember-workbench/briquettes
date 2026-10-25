# Agent Execution Settings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Freeze per-activity model and MCP settings from configuration and generate isolated Codex sessions.
**Architecture:** Harness-independent settings live in internal/agentconfig. The definition catalog resolves selections; orchestration carries them; the Codex adapter owns native serialization. Legacy snapshots retain their current behavior.
**Tech Stack:** Go, strict YAML/JSON configuration, Temporal, Codex CLI, Kustomize.
**Spec:** docs/superpowers/specs/2026-10-25-agent-execution-settings-design.md

## Global Constraints

- Keep credentials out of snapshots and logs; environment references only.
- Preserve omitted versus explicitly empty tool maps through serialization.
- Codex first, no Codex-native options in shared configuration types.
- Keep approval/sandbox policy deployment-owned.
- No cluster or secret-store access; local homelab rendering only.

## Review Focus

- Empty tool selections must survive JSON freezing and disable default MCP servers.
- Retries and reused workers must not observe changed defaults or another invocation's settings.
- Configuration must not supply reserved service credentials as model/MCP environment references.
- A configured invocation must not inherit legacy TOML or model/provider overrides.
- Legacy snapshots and unsupported harnesses must have explicit, tested behavior.

### Task 1: Configuration and resolution
**Files:** internal/agentconfig/{model,validate}.go, internal/definition/{model,catalog,catalog_load,catalog_resolve,execution}.go, internal/definition/agent_settings_test.go.
**Interfaces:** agentconfig.Settings, Worker, Runtime, Provider, MCPServer; Catalog resolves Runtime per step into Execution.AgentSettings.
- [x] Write catalog tests for defaults, step overrides, explicit empty maps, catalog tool selection, invalid settings, detached copies, and changed digests.
- [x] Run tests and observe failure before implementation.
- [x] Implement typed settings, validation, catalog resolution and snapshot copying.
- [x] Run definition tests.

### Task 2: Activity transport and native sessions
**Files:** internal/agent/{messages,activity}.go, internal/orchestrator/{workflow,dispatch}.go, internal/harness/{briquettes,session,codex}.go, internal/harness/runtime_config.go and tests.
**Interfaces:** AgentContext.Runtime and harness.Request.Runtime carry *agentconfig.Runtime; request-local briquettes configuration handles credential selection without shared mutation.
- [x] Write failing tests for generated TOML, native/environment precedence, credential references, cleanup, mismatch rejection and legacy sessions.
- [x] Implement runtime propagation, generation and request-local environment setup.
- [x] Test actual fake-CLI invocation boundaries and orchestrator activity payloads, including retry preservation.
- [x] Run harness, agent and orchestrator tests.

### Task 3: Capture, examples and deployment migration
**Files:** internal/capture/session.go, internal/agent/activity.go and tests, config/factory.yaml, docs/workflow-contract.md, README.md; homelab briquettes configuration and worker manifests.
**Interfaces:** capture.SessionInput.Model optionally supplies per-invocation metadata; existing session context holds tool configuration.
- [x] Write failing capture tests proving per-attempt metadata replaces process defaults without affecting other attempts.
- [x] Implement capture override; document configuration and compatibility.
- [x] Migrate homelab role configuration and remove native TOML mounts/generators after staging rollout-compatible image instructions.
- [x] Run complete Go suite, race tests for changed packages, generation checks and local Kustomize rendering.
- [x] Review complete diff and address material findings.

## Implementation record

Implemented on `feat/agent-execution-settings` in both repositories. The capture interface accepts `SessionInput.Runtime` rather than a complete model override so it can preserve worker-owned backend/CLI metadata while recording the invocation's requested settings. The checked-in application factory and homelab factory both define role defaults and connection catalogs directly. Compose no longer supplies competing model/provider defaults; the separate example fragment was removed. Legacy catalogs and frozen executions without runtime settings retain compatibility.

User-approved UI follow-up: display requested model and reasoning in execution activity details, distinguish provider-reported model when present, align run metadata on the baseline, and reserve the compact collapsed workflow/step-row height while loading and allow expanded execution details to grow naturally. A silent status-badge placeholder preserves the title-row layout until status arrives. The page heading shows the task title (legacy task supported), retaining the run ID only in metadata and using a generic heading if title data is unavailable. Partial history refreshes preserve previously loaded run metadata. The sample-data preview uses actual dashboard rendering and styles. MCP selection remains inspectable in session-context history.

Verification: full `go test -p 1 ./...`, race tests for changed Go packages, `go vet ./...`, all 56 dashboard tests, unchanged generated REST output after `go generate ./api`, clean diff whitespace/formatting, local homelab Kustomize render, resolution of all five homelab workflow selections, and Python TOML parsing of generated configuration. Independent review found no actionable issues. Native execution tests use fake CLI processes; the deployed pinned CLI was not exercised against live model or MCP endpoints.

Deployment remains pending: the homelab image reference must point to the application PR image before the configuration migration is reconciled. The dependent homelab PR is queued pending that image build. No changes were deployed or merged; no cluster or secret store was accessed. Old jobs relying on mounted native files must drain before mounts are removed.

User-requested simplification: removed the extra worker tool permission layer. Defaults and step overrides select tools from the shared MCP catalog; populated settings use block-style YAML in both factory files. Homelab must track the resulting briquettes PR image.

## Dashboard follow-up

User approved a right-aligned status pill in the metadata row and a collapsible Workflow activity panel, collapsed by default. Local production changes also remove the duplicate normal collecting notice, use consistent loading/step row geometry, distinguish execution boundaries in the journey, and limit live-following footer text to active runs. The linked Trollee ordering issue is addressed locally by read-time authoritative scheduler evidence (see docs/history-ordering.md); its DB regressions and full Go suite pass. The follow-up includes production code and regression coverage.

The user requested one terminal tab per logical agent visit (coder visit 1, reviewer visit 1, coder visit 2), ordered by actual execution, within the existing terminal header with subtle dividers and an active indicator. Retries belong to the same logical visit tab; output and scroll position are separate per tab. Production tab data loading fetches the selected visit's sessions (including retries) with the existing session filter and preserves a bounded 2,000-event window. Switching tabs reloads saved output even when it was evicted from the global tail. Matching live events are buffered during HTTP replay. Failed initial replay stays pending until a complete retry succeeds, and older SSE replay cannot displace the loaded recent window. The served sample-data mock now imports the real SPA and supplies mock API/EventSource responses.

Tab-state preference (confirmed): maintain selected visit and per-tab scroll positions in SPA state keyed by repository/run, and persist the view preferences in sessionStorage. Restore them on run navigation and page reload within the same browser session. Nothing is stored on the server.

Tab labels (final correction): short sequential step labels such as implement-1, implement-2, review-1 in execution order, numbered separately per step. Put role, step, visit, execution and state in the tooltip; no extra execution text beside the label. Logical-visit identity remains stable independently of the label.

Mobile select placement (confirmed): above the terminal, between Workflow activity and terminal, rather than inside the terminal header. Desktop tabs stay in the existing header. Mobile page scrolling uses outer document flow, and pull-to-refresh only claims gestures when every enclosing scroller and the page are at the top. Sidebar run entries show the title before the ID.

Follow-up verification: 71 Node tests pass, including session-filtered loads, retry grouping, persisted selection, navigation, replay failures with live output, stale SSE replay, and mobile refresh-boundary behavior. Full Go suite, history/dashboard/API race checks and vet pass. Independent review identified two replay issues; both were reproduced with regressions and fixed before publishing. No cluster or secret-store access was used.
