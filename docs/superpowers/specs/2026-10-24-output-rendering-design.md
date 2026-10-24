# Output rendering and scrolling

Implement the user's approved frame batching and incremental output updates, with gentle scrolling for new output. Retain full replay and existing server filtering contracts.

## Approach

Coalesce application paints with requestAnimationFrame. Reconcile output by event identity, reusing unchanged nodes and replacing changed provider phases while retaining expanded details. Keep grouping, selected-run isolation, generation replacement and the 2,000-event window.

A dedicated follower owns scroll animation and cancellation. First output in a selection positions immediately; subsequent output eases toward the latest position. User upward scrolling, Jump to top and selection changes cancel animation. Programmatic scroll events must not disable following. Reduced motion uses immediate positioning. Resize-driven adjustments use the same follower.

## Alternatives

Frame batching alone reduces replay cost but still rebuilds unchanged output. Incremental updates plus batching address both causes, as approved by the user. Native smooth scrolling is simpler but repeated retargeting and identifying programmatic scroll events need care; use a bounded frame animation with an explicit written position instead.

## Verification

Behavioral tests cover burst batching, unchanged node retention, changed phase replacement, detail expansion, grouping, eviction, stale selections, smooth following, user interruption and reduced motion. Repeat the diagnostic replay benchmark. No new frontend dependencies.
