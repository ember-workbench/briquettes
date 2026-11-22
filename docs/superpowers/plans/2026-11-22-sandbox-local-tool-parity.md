# Sandbox local-tool parity implementation plan

> Superseded implementation record: the injected helper was an unapproved
> architectural addition and is removed. Current behavior is documented in
> `docs/workflow-contract.md`; tools now use kagent's existing file/process APIs.

> **For agentic workers:** Use superpowers:executing-plans. Track verification and decisions below.

**Goal:** Replace agent-facing sandbox primitives with the six agreed `br_sandbox_*` local-tool equivalents.
**Architecture:** A stdlib helper executes file operations and bash in the guest. Briquettes resolves the work item, submits data through gRPC, waits for completion, and returns bounded readable text.
**Tech Stack:** Go, kagent gRPC, MCP Go SDK.
**Spec:** docs/superpowers/specs/2026-11-22-sandbox-local-tool-parity-design.md

## Global constraints

- Names: br_sandbox_read_file/write_file/edit_file/list_files/grep_file/bash.
- Bash: default 60 seconds; maximum 600 seconds; stop descendants on return/cancel.
- Results: readable text; 64 KiB capture; no agent process handles/base64.
- Shared repository checkout and existing association/lifecycle checks.
- Replace superseded behavior; no compatibility path or deployment.

## Review focus

- Shell quoting and Unicode inputs must be data, not source interpolation.
- Output over the capture limit must not block the command or grow memory.
- Cancellation must stop both helper and command descendants.
- Failed or ambiguous edits must preserve file content.
- Guest/helper packaging and MCP timeout settings must support the 600-second contract.

## Task 1: Local tool behavior

- [x] Add failing tests in internal/sandboxexec for file read/write/edit/list/grep and bash success/failure/cancel/truncation; run go test ./internal/sandboxexec and observe RED.
- [x] Implement local behavior adapted from the pinned kagent source, retaining license attribution. Add typed inputs and bounded JSON helper entry point in cmd/sandbox-tools.
- [x] Run go test ./internal/sandboxexec ./cmd/sandbox-tools; expect PASS.

## Task 2: Guest transport and application boundary

- [x] Add failing transport tests for one start + follow stream, readable output, explicit exit, timeout/cancel cleanup, no retries and helper installation.
- [x] Replace the service's file/process methods with scoped tool execution. Keep clone lifecycle primitives internal. Install the helper before starting repository clone; package its executable in Docker and wire its bytes in cmd/api.
- [x] Run go test ./internal/kagent ./internal/sandboxes ./internal/coordination; expect PASS.

## Task 3: MCP replacement, integration and guides

- [x] Change wire expectations first: six new schemas/names and text results; old operations absent; run focused tests and observe RED.
- [x] Replace registrations and schemas. Exercise real helper behavior through a local guest server and application ownership routing in tests/integration.
- [x] Update README, workflow contract, architecture, events, storage/recovery and development guidance where affected. Explain matching deployment allowlists and fresh conversations.
- [x] Run go test ./..., go vet ./..., go test -race ./...; expect PASS. Review entire change and address material findings.

## Execution ledger

- Baseline: focused packages and tests/integration pass before changes.
- User selected local-tool parity and explicitly requested proceeding; use inline execution in current clean checkout on feat/sandbox-local-tool-parity.

- Task 1: complete. Added failing file/shell behavior tests, then implemented helper; tests passed.
- Task 2: complete. Transport tests first failed for missing APIs; scoped execution, packaged helper installation and streamed results now pass.
- Task 3: complete. Full tests, vet and race checks pass after review corrections; compiled helper smoke check and Linux amd64 cross-build pass. Companion allowlist patch passes git apply --check against homelab.
- Review fixes: canceled mutations and FIFO write/edit/list reproduced RED; regular-file validation and context checks made them GREEN. Edit replacement expansion exceeded 64 MiB in RED; bounded result size now rejects before allocating/mutating (GREEN).
- Review fix: cancellation sent TERM without observing exit (RED); cleanup now follows to explicit exit, escalating to KILL if needed.
- Ruling: Preserve native process-group cleanup semantics. Explicitly daemonized children that create a new session can escape, as in the pinned local tool. Stronger descendant containment would exceed requested parity; documentation scopes ownership to the command process group.
- Ruling: Add a 64 MiB limit for existing/edit-result size and reject special files. This preserves ordinary local-tool behavior while avoiding helper OOM and uninterruptible FIFO opens; exceptionally large edits require bash/file-oriented workflows.
- Deployment: matching homelab allowlist patch prepared in output/homelab-sandbox-tool-parity.patch; not applied or deployed.

- Integration limit found during Codex discussion: pinned kagent's Codex MCP adapter omits tool_timeout_sec and ignores RemoteMCPServer timeout. Codex documents a 60-second default. Briquettes's 600-second contract is implemented, but >60-second calls through that harness require upstream integration work; no live model run performed. Documented in docs/development.md.
- Final verification: scripts/ci-go.sh run exits 0 (vet, full tests, race tests); git diff --check clean; native helper smoke and Linux amd64 cross-build pass. Checks completed before publication; no deployment performed.

- PR handoff: role prompts explicitly distinguish shared br_sandbox_* operations from local built-ins; homelab vendors the exact files and records their Briquettes commit.
