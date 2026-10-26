# Agent execution settings

Allow worker-owned `factory.yaml` configuration to control native execution settings for Claude and Codex. Reviews can delegate to specialist agents; being a review must not silently remove built-in tools. Remove the redundant dashboard Runs link in the same requested PR.

## Approach

Use typed, harness-specific `agent.claude` and `agent.codex` settings on workers. This preserves each CLI's vocabulary without arbitrary argument injection or a misleading common sandbox abstraction. Hardcoded flags alone would fix Claude but keep policy in application code; copying unrestricted native files would compete with frozen settings.

Claude defaults: `tools: [default]`, `permission_mode: bypassPermissions`. Explicit `tools: []` disables built-ins; an explicit list selects named built-ins. Codex defaults: `approval_policy: never`, `sandbox_mode: danger-full-access`, `multi_agent: true`. Only the matching harness settings are accepted. Step overrides remain limited to existing model, effort and MCP selections.

Resolve defaults and copy settings into immutable execution snapshots. Validate at catalog startup and again at activity dispatch. CLI arguments apply resolved permission/tool/sandbox values; Codex native configuration applies the multi-agent flag. Legacy Codex invocations without a runtime retain their existing environment/request sandbox behavior. Claude legacy invocations receive the new normal-tool/unattended defaults.

MCP selection remains a separate concern: factory settings determine registered servers and retain selected tool metadata. Claude bypass mode does not enforce a per-tool permission allowlist on a registered server; gateway authorization is a separate planned boundary. Do not claim this PR implements gateway enforcement or filesystem read-only enforcement for Claude reviews.

Preserve provider credentials, private session files, process cancellation, output capture, and response contracts. Do not change historical design records. Document that settings affect new executions, and retries keep the frozen selection.

## Verification

Exercise native command boundaries with existing fake CLI helpers: both review and implementation get default tools, custom settings reach the CLI, settings survive snapshot serialization and are detached from catalog mutation, and invalid or wrong-harness options fail before CLI launch. Run the full Go/race/vet and frontend suites plus integration checks. Check pinned CLI help for supported native flags; live model delegation is a separate verification limit unless actually exercised.
