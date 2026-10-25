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
