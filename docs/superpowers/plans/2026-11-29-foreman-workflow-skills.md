# Foreman workflow skills implementation plan

**Goal:** Extract the existing foreman procedures into two skills without changing
workflow policy.

**Spec:** [Foreman workflow skills](../specs/2026-11-29-foreman-workflow-skills-design.md)

## Changes

- [x] Keep repository-change work items open through PR/branch handoff and follow-up
  corrections; complete only after confirmed merge, as requested by the user.
- [x] Include the exact Briquettes work-item ID in PR bodies as
  `Briquettes-Work-Item: <work-item-id>` and in branch-only handoffs.

- [x] Move coordination and expert briefing instructions into
  `skills/briquettes/foreman/coordinate-change/SKILL.md` and publication
  instructions into `skills/briquettes/foreman/publish-change/SKILL.md`.
  Give each a clear selection description. Preserve applicable Warp attribution
  and include the referenced `LICENSE.warp` in each derived skill directory.
- [x] Trim `charts/briquettes/files/agents/foreman.md` to standing role,
  communication, authorization, continuity, and runtime rules. Require selection
  and loading from the available skill catalog without skill names or paths.
- [x] Bind both skills in `charts/briquettes/templates/agent-templates.yaml`
  using paths `briquettes/foreman/coordinate-change` and
  `briquettes/foreman/publish-change`. Reuse the existing skills image and
  registry handling. Keep the existing empty-image rendering behavior; document
  that running the canonical foreman requires the skills image. Release packaging
  already supplies its digest. No inline fallback or new configuration framework.
- [x] Update `skills/README.md`, `README.md`, `docs/how-it-works.md`, and chart
  usage guidance and values comments for the foreman bindings and folder layout.

## Checks

- [x] Update existing chart contract tests for the foreman's two nested skill
  bindings, including registry overrides and empty-image behavior. Run
  `scripts/ci-helm.sh` and validate both skills' frontmatter.
- [x] Compare the extracted instructions with the original foreman prompt for
  omitted or changed policy. Keep ponytail unchanged; expert prompts are covered by
  the extension below.

The existing Dockerfile already copies the nested skills into the OCI image.
No Docker build, model calls, live-agent evaluation, publication, or rollout is
needed for these local changes. The user will exercise and tune the agents after
rollout. Local chart checks and skill frontmatter validation passed.

## Extension: spec, review, and implement

- [x] Extract the existing spec, review, and implement procedures into
  `skills/briquettes/spec/develop-specification/SKILL.md` and
  `skills/briquettes/review/review-change/SKILL.md`, and
  `skills/briquettes/implement/implement-change/SKILL.md`, retaining attribution and
  a local `LICENSE.warp` in each folder.
- [x] Keep role, authority, tools, and input/output contracts in the three core
  prompts; add catalog-based skill loading without hardcoded skill names.
- [x] Bind each skill to its expert, extend existing binding/registry/empty-image
  tests, and update skills and chart usage docs.
- [x] Run chart checks, validate frontmatter, and compare the moved procedures
  against the originals. Agent evaluation remains with the user after rollout.
