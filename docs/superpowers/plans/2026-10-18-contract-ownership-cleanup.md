# Contract Ownership Cleanup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Centralize workflow operation declarations in contracts and consistently use owning-package constants without changing wire values or behavior.

**Architecture:** contracts owns typed payloads, operation field/output/outcome declarations, and their pure validation. operations resolves bindings and decodes activity results against those declarations. Domain constants remain separate from unrelated values that share their spelling.

**Tech Stack:** Go and existing contract/Temporal tests.

**Spec:** AGENTS.md plus the user's explicit approval to centralize declarations and fix constants in the changed implementation.

## Implementation status

Implemented, including a followup correction for the worker/harness config
loaders, backend dispatch, session setup, and shared artifact storage defaults.
Full Go tests, internal race checks, vet, Compose validation, and diff checks
passed. Literal test expectations preserve the existing wire values and loader
behavior. The user explicitly approved including this plan in the PR.

## Constraints

Keep all earlier work and all new changes uncommitted. Keep the current wire schema and runtime behavior. Tests assert literal external values. Existing user approval covers inline execution; no extra approval gate.

### Task 1: Centralize operation declarations

- [x] Add literal contract tests for implementation fields, exports, outcomes, and independent descriptor maps; observe the missing contracts API.
- [x] Move OperationField, OperationContract, DescribeOperation, ValidateOperationStep and ValidateOperationValue into internal/contracts/operations.go. Remove the declarations from operations and update all callers directly; no compatibility aliases.
- [x] Run contracts/operations/definition/orchestrator tests.

### Task 2: Reuse domain constants

- [x] Define shared field names, value kinds, completion/review/CI outcomes, graph limits and route prefix in contracts, preserving every wire literal.
- [x] Reuse constants across declarations, binding, result validation, dispatch, agents, Git publication, CI, loading and worker guards. Keep progress stages and external GitHub statuses separate from workflow outcomes.
- [x] Name agent/Git filesystem conventions and operational limits in their owning packages; retain independent constants for unrelated equal limits.
- [x] Review the changed production paths for remaining duplicated literals; tests keep literal expectations.

### Task 3: Verify

- [x] Run full Go tests, internal race suite, vet, Compose validation, and diff check.
- [x] Get a fresh scoped review; fix substantive findings with regression checks.
- [x] Report the central declaration location and verification, leaving everything uncommitted.

## Review focus

Field names and JSON value kinds are distinct concepts even when their literals match. CI decision values must remain distinct from GitHub's external status/conclusion vocabulary. Worker visit guards and graph validation must share the same visit limit. Contract maps must remain independently mutable for private completion decoding. No alias layer should retain duplicate declaration ownership.
