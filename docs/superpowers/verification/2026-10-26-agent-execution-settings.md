# Agent execution settings verification

## Behavior

- Worker-owned `agent.claude` and `agent.codex` configuration resolves into immutable execution runtimes; workflow steps cannot override it.
- Claude implementation/review defaults use normal built-in tools and bypass permissions. Explicit lists and empty tool selections remain configurable.
- Codex defaults use never approvals, full access and enabled multi-agent support. Explicit false and restrictive sandbox settings survive resolution and serialization.
- Registered MCP servers remain factory-selected. Claude bypass mode does not enforce per-tool MCP authorization; gateway enforcement remains separate planned work.
- Removed the redundant sidebar Runs link, renderer update and unused CSS.

## Evidence

- Configuration and native invocation tests failed against the old implementation: custom fields were rejected, execution snapshots lacked defaults, Claude used the old whitelist, and Codex lacked the multi-agent selection.
- Focused agentconfig, definition, harness, dashboard and API tests passed after implementation.
- `scripts/ci-go.sh test`, `scripts/ci-go.sh race`, and `scripts/ci-go.sh vet` passed in isolated Docker controllers.
- `scripts/ci-integration.sh` passed; the integration suite reported 140.828 seconds.
- `node --test internal/dashboard/*.test.mjs` passed all 75 tests.
- Final targeted race tests cover native policy, snapshot detachment, malformed policy rejection before launch, and existing harness lifecycle behavior; targeted vet and whitespace checks passed.
- Installed Claude 2.1.287 matches the pinned image version; its help confirms supported tool and permission-mode flags. The pinned Codex 0.162.1 image accepts explicit multi-agent enable/disable flags, and disabling reports `multi_agent stable false` without a model request.

## Review and limits

Independent review identified a Codex precedence issue: a trusted checkout can override a home-config-only multi-agent setting. A regression test failed without explicit CLI feature flags, then passed after applying `--enable`/`--disable multi_agent`. No other material review findings were reported. A further regression rejects option-shaped Claude tool names before CLI launch.

Sandbox restrictions initially blocked a local test-server port and some Go cache access. Those checks were rerun outside the sandbox and passed.

Live model calls and actual two-reviewer delegation were not exercised. The PR verifies registration, configuration propagation and invocation mechanics; it does not claim live gateway/model evidence. The Trollee ticket remains in progress until the changes land.
