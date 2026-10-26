# Claude harness through the existing gateway

## Intent and scope

Enable configured Claude Code invocations through the already-working homelab
Ollama gateway, with messages and tool activity visible in execution history.
The user approved the provider split, Claude configuration support, native
runtime translation, and event parsing. Gateway configuration and connectivity
work are unnecessary: ai-work already uses this route successfully.

## Approach

Extend the existing native harness adapters and our own history transformers.
Keep shared workflow resolution, immutable runtime snapshots, capture transport,
process supervision, and history projections. Claude Code owns the model/tool
loop; Briquettes interprets its CLI output, not the upstream Anthropic wire stream.

Alternatives considered: adopting agentexec was previously evaluated and declined
in docs/research/2026-10-21-agentexec-review.md; retain our own transformers.
Only changing the provider URL is insufficient because runtime validation,
native settings generation, history startup, and rendering currently gate Codex.
The selected approach follows the user's approved scope and existing seams.

## Providers and worker selection

Rename model_providers.gateway to codex and update its worker references. Add
model_providers.claude with URL
https://service-01.example.invalid/llm/ollama and api_key_env
ANTHROPIC_AUTH_TOKEN. Mirror ai-work's ignored placeholder token, ollama;
set ANTHROPIC_API_KEY to an empty value for configured Claude invocations.
Do not change gateway manifests or introduce gateway authentication discovery.

Keep the existing coder/reviewer defaults on Codex. Document switching a worker's
harness/provider/model together and setting its deployment AGENT_BACKEND to
claude. Use ai-work's glm-5.3 as the documented model example, not an added model
availability check. Provider identity remains a user-defined catalog name;
there is no new provider-type field or harness inference from provider names.

## Frozen Claude runtime

Allow claude in both catalog resolution and activity-input runtime validation.
Dispatch native configuration generation by runtime harness, retaining Codex and
mock behavior. Resolve credentials at the worker; snapshots contain environment
names only. Preserve legacy invocations without Runtime settings.

Generate trusted per-invocation Claude settings and an HTTP MCP configuration
outside the checkout. Apply the frozen model and provider environment. Use
explicit CLI settings/MCP selection so checkout or mounted configuration cannot
silently supply competing connections or settings. An empty selected MCP map
must disable MCP discovery. Selected tools use native mcp__SERVER__TOOL names;
only catalog selections are permitted under the existing dontAsk permission
mode. Keep the current built-in read/write tool policy and reviewer restrictions.
MCP bearer values are resolved at invocation time and kept out of history/logs.
Session files have private permissions and retain the existing cleanup lifecycle.

Support Claude's native low/medium/high/xhigh reasoning settings and omitted effort;
reject unsupported nonempty effort values for Claude explicitly rather than
silently dropping or inventing a conversion for Codex-specific levels. Validate
this after step overrides are resolved and again at the activity boundary.
The installed CLI matches the image pin, 2.1.287. Its help confirms --effort
low/medium/high/xhigh/max, --setting-sources, --settings, --mcp-config and
--strict-mcp-config. The shared settings vocabulary does not include max; adding
a new shared effort value is outside this change.

## Streaming result and source capture

Run Claude with stream-json and the verbosity required by the pinned CLI.
Consume newline-delimited CLI records while retaining the terminal result and
structured_output semantics. Do not buffer the entire conversation as a final
response; preserve existing bounded-memory and diagnostic behavior. Malformed or
missing terminal results and is_error results fail the invocation. Telemetry
failures continue to degrade capture without retrying successful model work.

Enable Claude history startup. Capture records carry a dedicated claude source,
a Claude stream-json format, and the installed Claude version; expose the pinned
Claude version in the image and load backend-specific version metadata.
Preserve raw CLI record bytes for replay and download. Legacy Codex/mock records
and their version handling remain compatible.

## Interpretation and dashboard

Add claude to the OpenAPI source enum before regenerating wire code. Extend domain
source validation and register a Claude transformer in the API. Check database
constraints; the history reset below requires a new ordered migration regardless.

Normalize complete assistant text/thinking blocks, tool_use and user tool_result
blocks, session initialization, terminal success/errors, and authoritative usage.
Use stable per-block identifiers: message UUID plus block index for messages,
tool_use_id for tool results and calls. Preserve tool input, output and error
status and distinguish tool calls from their results. Handle multi-block records
without losing events. Preserve unknown records as unsupported interpretation;
malformed recognized records are failed interpretation, never fabricated output.

Use completed CLI assistant/user records for messages and tools; do not also emit
partial stream-event copies of the same blocks. Emit terminal session usage
once, keeping input/output/cache-read/cache-write counters separate and absent
values unknown. Do not add message counters to terminal totals. Keep existing
worker response acceptance as the authority for workflow result validation.

Define one shared normalized payload contract for both Codex and Claude messages,
tool calls/results, commands, file changes, reasoning, searches, plans and errors.
Both transformers translate provider-specific data into that contract. The
dashboard consumes only this common contract, with no Claude/Codex payload
branches or retained old-payload fallback. Raw provider data stays in source
records for inspection. Stable normalized item IDs must work with existing phase
replacement. Remove the Codex-only source gate and unsupported Claude warning
once the pipeline is enabled. Preserve model metadata display.

## Fresh history migration

The user explicitly chose to discard the few existing runs and start fresh,
superseding historical repair and reprocessing. Add one ordered migration that
truncates the history data together: execution_events, source_processing,
source_records, agent_sessions, activity_attempts, step_visits,
collector_executions, executions, and jobs. Use an explicit table list rather than
unbounded CASCADE. Reset collector_state.capture_start to the migration time so
old Temporal executions are not rediscovered. Keep the history_publication
counter monotonic to avoid reusing previously published SSE cursors.

Apply this only through the existing deployment migration command; do not run it
against the live database during implementation. This removes stored API history
and job projections; it does not cancel Temporal workflows, delete repository
checkouts, or remove artifact files. Run the deployment after existing work has
finished and its worker outboxes have drained, with old API/collector instances
stopped, so old writers cannot refill the reset database.

The down migration cannot restore discarded history and must say so explicitly.
Keep applied migration files immutable under repository conventions. There is
no repair job, startup replay hook, old-to-new payload translator, or historical
compatibility layer to remove after deployment.

## Compatibility and boundaries

This extends the explicitly Codex-first scope of
2026-10-25-agent-execution-settings-design.md; frozen settings, credential
references, overrides and legacy snapshots keep their established semantics.
No new parser dependency, model discovery, gateway changes, cluster deployment,
arbitrary native configuration passthrough, or change to default worker harnesses.
No REST endpoints change; source enum expansion is additive. The normalized event
payload contract is deliberately breaking. Deploy the transformers and dashboard
together with the fresh-history migration.

## Verification

Use Superpowers test-first implementation with behavioral coverage for resolution,
frozen native settings, credential mapping, MCP selection/empty selection,
read-only policy, and conflicting legacy values. A fake CLI verifies arguments,
child environment, streaming final extraction, errors and cancellation without
making model calls. Fixture-driven history tests cover multi-block messages,
paired tool IDs/results, malformed/unknown records, version checks, usage totals
and exact original capture. API tests verify Claude ingestion and interpretation.
Dashboard tests cover the common payload contract with identical presentation for
both sources, readable text/tools/errors, and existing reconciliation. The reset
is a one-off early-development migration: use the existing PostgreSQL suite to
exercise migration application and normal operation, without dedicated reset
fixtures or a permanent historical-data upgrade test scaffold.
Run the repository's required Go, dashboard, generated-code and integration checks;
report any checks unavailable in this environment. No gateway probe or live paid
model execution is needed for this implementation.

## Design review

A fresh builder review of the initial design found no important unanswered
planning questions. Subsequent user corrections require shared payload
normalization and a destructive fresh-history migration instead of repair.
