# Output rendering implementation plan

> Execute inline using superpowers:executing-plans; the user authorized batching, incremental rendering and gentle scrolling.

**Goal:** Remove repeated panel reconstruction and gently follow new output.
**Architecture:** Frame-scheduled application paints; keyed output reconciliation; a scroll follower with explicit animation ownership.
**Tech Stack:** Embedded browser ES modules, node:test, Go asset serving.
**Spec:** docs/superpowers/specs/2026-10-24-output-rendering-design.md

## Constraints

Preserve full replay, event replacement, scrolling pauses, bounded retention and public HTTP contracts. No dependencies.

## Review focus

Expanded event details survive unrelated updates; grouping remains correct after replacements and eviction; animation events preserve follow intent; upward input cancels movement; switching runs cancels stale work.

## Tasks

- [x] Add failing renderer tests for node reuse, replacement, grouping, eviction and selection reset using the existing DOM test boundary.
- [x] Reconcile keyed event/group nodes in render.mjs; cache visible output until its version changes.
- [x] Add failing app test for a burst of SSE events sharing one animation frame; schedule paint and cancel pending work at page exit.
- [x] Add failing follower tests for animation, pause, retargeting, reset and reduced motion; implement follow.mjs and integrate all scroll owners.
- [x] Serve the new module and test its route; update execution-history documentation.
- [x] Run dashboard JS/Go tests, repeat replay measurements and inspect the final diff.
