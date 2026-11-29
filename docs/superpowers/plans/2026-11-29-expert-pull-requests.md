# Expert Pull Requests Implementation Plan

> Execute inline using superpowers:executing-plans. User authorized implementation.

**Goal:** Let authoring experts deliver one PR while foreman coordinates.
**Architecture:** A shared PR skill and role-scoped chart bindings; workspace-first
work, repository-defined artifact/delivery conventions, explicit expert reports.
**Tech Stack:** Helm, Go chart contract tests, file-based prompts/skills.
**Spec:** [Design](../specs/2026-11-29-expert-pull-requests-design.md).

## Constraints and review focus

- Review has no GitHub access. Foreman has read operations and readiness updates.
- Preserve metadata, templates, conventions, work-item marker, and retry recovery.
- Repo without artifact conventions returns findings; no invented spec files.
- Repo/user may require no PR. Keep one branch/PR across spec and implementation.
- Workspace owns work/review; no routine PR polling; pending review keeps draft.

## Tasks

- [x] 1. Extend charts/contract_test.go for role tools, egress and shared skill
  bindings; run with HELM_BIN=helm and observe failure on existing templates.
- [x] 2. Replace publish-change with shared manage-pull-request; adjust expert
  and foreman prompts/workflows; retain attribution. Update template skill,
  tool and egress bindings, with read/write helper separation. Rerun chart tests.
- [x] 3. Update skills/README.md, chart README, architecture and affected contract
  guides; run skill validation, baseline/updated behavioral scenarios, Helm CI,
  default Go checks, diff checks and an independent whole-change review.

## Evidence

Baseline scripts/ci-helm.sh passed before changes. A fresh-context baseline
scenario followed current instructions: spec cannot publish; draft routed through
implement/foreman and gated by review; only foreman has GitHub MCP.

The new rendered skill/access expectations failed against the baseline, then
passed after the bindings changed. Independent forward testing of six delivery
scenarios found no blocking contradiction: proposal draft then wait, response-only
spec, implementation updating a proposal PR, branch-only workflow, uncertain PR
creation, and foreman readiness. Tightened the implement prompt's PR conditional
and preservation of unclear-authorship PR sections from that feedback. These are
read-only behavioral exercises, not live GitHub or model-provider integration tests.

Final verification: scripts/ci-helm.sh (strict direct/gateway lint and chart
contracts), scripts/ci-go.sh (vet, default tests and race tests), shared skill
quick_validate.py, and git diff --check passed. The skill validator used cached
PyYAML through uv after the default Python lacked it. Independent whole-change
review found no substantive defects; re-evaluation after trimming duplicate
instructions preserved all six scenarios and metadata requirements. No live
GitHub mutation, provider call, image release or cluster rollout was performed.
The earlier research report remains outside this feature's change set.
