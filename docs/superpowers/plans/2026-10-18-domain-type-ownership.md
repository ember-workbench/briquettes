# Domain Type Ownership Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Remove the generic contracts package and give types, policy and constants their real owners.

**Architecture:** API owns transport messages; definition owns configuration and
frozen snapshots; execution owns only runtime identity/progress/history. Operations
uses narrow descriptions/bindings rather than whole workflow steps. Domain
messages, validation and constants live in existing owning packages.

**Tech Stack:** Go, Temporal, YAML. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-10-18-domain-type-ownership-design.md`.

## Global Constraints

- Preserve JSON fields/order, Temporal names, errors, limits, phase hashes and recovery.
- Keep named constants with their owners and use literal external expectations.
- No aliases, new job/protocol packages, or external effects in workflow code.
- Continue in the current PR checkout and preserve the pending documentation edits.
- Leave implementation, design and plan uncommitted for review.

## Review Focus

- The new execution package must remain limited to the shared runtime model.
- Definition must not depend on API requests; operations must not depend on definition.
- Struct embeddings/order must preserve JSON bytes and receipt/snapshot digests.
- Workspace phase IDs, records and invocation identity must remain unchanged.
- Constants must have an owning home and current documentation must match it.

## Task 1: Relocate domain and transport messages

**Files:** Remove `internal/contracts`; add owning message/model files in api,
definition, execution, operations, gitops, agent, githubci, githubpr, workspace and
artifact. Update Go callers in cmd/internal/tests/integration directly.

**Interfaces:** API `Request`, `Status`, `Submission`; definition configuration
models and `Execution`; execution `Invocation`, `StepResult`, `VisitResult`, `Result`,
`Progress`; workspace `ID`/`For`; artifact `Ref`. Git messages retain their names;
PR/CI input/results use owning `Input`/`Result`; CI owns `Check`/`CheckReport`.

- [x] Move domain declarations and constants without aliases. Keep messages and their validators together.
- [x] Move the API request/status types into api, not a new job package.
- [x] Move configuration models/snapshots into definition and shared runtime identity/history into execution.
- [x] Preserve literal commit/agent JSON checks and move request/phase tests to their owners.
- [x] Run `go test ./... -timeout 90s`; expect PASS.

## Task 2: Put configuration policy and operation interfaces with their owners

**Files:** `definition/{model,execution,resolve,policy,vocabulary}.go`,
`operations/{binding_types,contracts,bindings,results,vocabulary}.go`, orchestrator callers and tests.

**Interfaces:** `definition.Resolve(jobID, workflow string, inputs map[string]string,
d Definition, source WorkflowSource, workers map[string]WorkerDescriptor) (Execution, error)`;
`ValidateLocator(workflow, repository, baseBranch string) error`;
`EffectivePolicy(StepPolicy, StepPolicy) StepPolicy`.
`operations.Describe(string, map[string]Binding) (Contract, error)`;
`BuildInput(string, map[string]Binding, execution.Invocation, BindingState) (Contract, any, error)`;
result decoding/completion takes a `Contract` rather than a workflow `Step`.

- [x] Move policy defaults and limits unchanged into definition, including the policy type.
- [x] Remove API request dependencies from definition and whole-step dependencies from operations.
- [x] Supply frozen worker identity and routing from the orchestrator, without adding effects.
- [x] Pin literal policy layering, snapshot JSON/digest and persisted workspace phase IDs.
- [x] Run `go test ./internal/definition ./internal/operations ./internal/orchestrator ./cmd/worker -timeout 90s`; expect PASS.

## Task 3: Align docs and verify the complete move

**Files:** README, how-it-works, current workflow contract and pending doc alignment.

- [x] Update current ownership maps/source links and distinguish historical design records.
- [x] Run gofmt, whitespace/local-link checks, full tests, internal races and vet; expect PASS.
- [x] Run isolated Docker recovery and persisted-history replay; expect PASS and isolated cleanup.
- [x] Perform one independent review of the uncommitted diff including new files; resolve substantive findings.
- [x] Leave all changes uncommitted.
