# Foreman-led Briquettes implementation plan

**Design:** [One structured decision per foreman turn](../specs/2026-11-14-kagent-foreman-design.md).

**Goal:** Use the same asynchronous A2A result path for foreman decisions and researcher reports. Briquettes owns validation and applies one foreman action per turn. No Briquettes MCP binding or tool Update protocol.

- [x] Add application foreman-result types and strict validation for `delegate` and `complete`. Keep application-side JSON Schema validation deferred as requested.
- [x] Make the kagent adapter return generic structured JSON without role-specific result types/selectors.
- [x] Replace MCP-driven coordination with one active invocation: fetch result durably, validate, then delegate or complete. Preserve stable application identities, private provider references, same-session continuation, callback matching, and the five-call budget.
- [x] Remove MCP handlers, tool Update contracts, tests, and displaced dependencies. Keep REST and callback wire contracts unchanged.
- [x] Update owning guides and state/sequence diagrams to describe the final result-only flow.
- [x] Verify focused contract/workflow/wire tests, the default vet/test/race checks, reproducible generation, the Go build, and the opt-in live Temporal smoke with fake agents.
- [x] Review the change, commit it, and update the existing application PR. Homelab changes and cluster rollout are separate subsequent steps.

Tests must check contract values using independent literals. New constants belong to their owning packages. Do not use deprecated APIs or add speculative configuration, schema registries, parallel routing, or recovery machinery.
