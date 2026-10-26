# Agent Execution Settings Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Configure native Claude/Codex execution per worker and remove the redundant Runs sidebar link.

**Architecture:** Worker settings resolve into immutable agent runtimes. Native adapters translate the matching typed settings into CLI flags and private configuration.

**Tech Stack:** Go, YAML/JSON, Claude/Codex CLIs, dashboard HTML/CSS/JavaScript.

**Spec:** docs/superpowers/specs/2026-10-26-agent-execution-settings-design.md

## Global Constraints

- Full native tool/delegation availability by default for both implementation and review.
- Factory execution policy is worker-owned; workflow steps cannot override it.
- Preserve frozen runtimes, credential isolation and explicit MCP registration.

## Review Focus

- Explicit false and empty tool selections must survive defaults and JSON round trips.
- Catalog mutations must not alter snapshots or subsequent resolutions.
- CLI flags must honor configured policy rather than environment defaults.
- Wrong-harness configuration and malformed activity inputs must fail explicitly.
- Claude bypass mode must not be documented as MCP authorization or enforced read-only access.

### Task 1: Native execution configuration and sidebar cleanup

- [x] Add failing configuration/snapshot and CLI-boundary tests for defaults, overrides, empty/false values, invalid inputs and both review/implementation roles.
- [x] Add typed worker/runtime options and shared default resolution/validation in internal/agentconfig.
- [x] Apply resolved options in internal/harness and retain legacy Codex behavior without configured runtimes.
- [x] Remove Runs HTML, its render reference and unused CSS; run dashboard tests.
- [x] Document worker configuration, precedence, new defaults and the MCP authorization boundary; add explicit defaults to config/factory.yaml.
- [x] Run focused tests, full Go/race/vet, frontend and integration verification; request independent review and fix material findings.
- [ ] Commit, push and open the requested PR. Keep the Trollee ticket in progress until merge.
