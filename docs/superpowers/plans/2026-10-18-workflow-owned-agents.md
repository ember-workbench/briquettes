# Workflow-owned Agents Implementation Plan

> **For agentic workers:** Execute inline using superpowers:executing-plans; use one fresh review of the completed change.

**Goal:** Make workflows own agent behavior and remove duplicated persona/catalog configuration.

**Architecture:** Typed agent modes and worker capabilities remain. Remove the
persona configuration layer, derive workspace identity from the assigned worker
owner, and use image-provided workflow catalogs in homelab.

**Tech Stack:** Go, Temporal, YAML, Docker, Kubernetes Kustomize.

**Spec:** [Workflow-owned agents](../specs/2026-10-18-workflow-owned-agents-design.md).

## Global Constraints

- Old-job compatibility is outside scope.
- Preserve `.workflow/` confinement, separate checkout retries, retained files,
  accepted-answer recovery, result schemas, worker identity checks, and ownership.
- Use existing application and homelab PR branches; preserve concurrent edits.
- Homelab validation is local only; no cluster or secret-store access.
- Push new application image before changing the homelab image pin.

## Review Focus

- Every `agent.run` mode remains registered without a persona allowlist.
- Removing prompt prose does not remove worker-owned Git/publication protocol.
- A forged checkout owner still fails before harness invocation.
- API and worker startup work with no persona files present.
- Homelab removes every obsolete catalog reference while preserving native settings and storage.

## Task 1: Remove persona configuration from application execution

**Files:** `internal/{contracts,definition,operations,agent,workspace,orchestrator,gitops}`, `cmd/{api,worker}`, associated tests.

**Interface:** `definition.Load(workflowDir)`; `Catalog.Worker(id)`; `WorkspaceID{JobID, OwnerID}`;
agent activities consume invocation and agent context without AgentIdentity.

- [x] Add and run failing catalog-without-personas and worker-without-PERSONA_FILE tests.
- [x] Remove persona types/fields/loaders/checks and derive ownership from the workspace manager.
- [x] Register all three typed agent activities for `agent.run`; keep result-contract validation.
- [x] Add fixed runtime protocol to prompt construction and retain optional inline/project guidance.
- [x] Adapt existing tests and verify mode dispatch, owner rejection, and response validation.

Expected: targeted packages pass and no runtime persona configuration remains.

## Task 2: Ship simplified defaults and validate the application

**Files:** `config/`, Compose files, active README/architecture/contract docs, integration fixtures.

- [x] Move worker declarations into workflows, infer operations, and remove worker/persona files/environment variables and keep workflow mode/file selectors.
- [x] Update documentation to explain workflow, worker, and project responsibilities.
- [x] Run full tests, race checks, vet, formatting, and isolated Docker recovery/replay.
- [x] Review the complete change; resolve substantive findings and rerun affected checks.
- [ ] Commit/push to pull request and rewrite its description around the final design.

Expected: application checks pass, PR updated, and new commit image builds successfully.

## Task 3: Remove homelab duplication and roll the new image proposal

**Files:** `apps/base/briquettes/` in homelab.

- [x] Remove copied catalogs and catalog ConfigMaps/mounts; use image workflow catalog and WORKER_ID.
- [x] Preserve native configuration, deployment environment, private PVCs, and publication credentials.
- [ ] Verify the new PR image manifest and update the centralized image pin.
- [ ] Render manifests, verify image/mount/storage references, and validate the bundled catalog with the new loader.
- [ ] Review, commit/push, and update pull request's description with validation and required project files.

Expected: both PRs reflect the simplified design, branches are clean, and no live deployment was changed.
