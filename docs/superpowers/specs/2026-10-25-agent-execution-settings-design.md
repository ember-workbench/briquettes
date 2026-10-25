# Agent execution settings

Approved direction: worker defaults plus workflow-step overrides are resolved at submission and frozen with the execution. Implement Codex first; keep domain types independent of native file formats and retain the legacy path for old executions and existing Claude deployments.

Factory configuration defines `model_providers` (URL and API-key environment reference), `mcp_servers` (URL, advertised tools, optional bearer-token environment reference), and worker `agent` settings. Worker agent configuration selects `harness`, `provider`, `model`, `reasoning_effort`, default `tools`. A step's `agent` contains only model/reasoning/tool overrides. Omitted tool maps inherit; `{}` disables MCP. Explicit selections replace, rather than merge, defaults and must name tools from the MCP catalog. Defaults require a model and provider; provider and harness are worker-owned. Only Codex and mock support the new settings initially; unsupported harnesses fail explicitly.

The frozen execution contains per-step runtime settings, selected provider and MCP connection definitions, and environment-variable names, never secret values. Native configuration and environment fallbacks do not override resolved settings. Old snapshots without runtime settings continue through the existing path. Retrying an activity uses the frozen runtime, not current catalog defaults.

The Codex adapter generates TOML in a fresh private session outside the checkout, points CODEX_HOME there, and removes it at invocation completion. Generation and process launching remain separate responsibilities; this creates a seam for future sandboxed tool execution but is not a confidentiality boundary against the current agent shell. Approval/sandbox policy stays deployment-owned. Model/provider CLI overrides are omitted for configured invocations to avoid competing sources. Only referenced credentials are added to the child environment, alongside existing explicitly permitted deployment variables.

Capture records the effective requested model and reasoning effort per attempt; full runtime/tool selection is available in the existing session-context artifact. No REST contract changes are required. Provider metadata remains sanitized.

Alternatives considered: retain mounted role TOML (does not freeze step overrides); pass everything as CLI flags (leaks backend details and is awkward for MCP); generate per-attempt native settings (chosen). Claude translation, gVisor, stdio MCP, arbitrary native configuration passthrough, and model availability discovery are out of scope.

Homelab migration moves role model/reasoning and coder Trollee settings into factory.yaml, removes native config mounts and generators, and keeps the image rollout explicit. Validate manifests locally; no cluster or secret-store access.

Review correction: use block-style YAML for populated tool selections; omit worker tools when none are selected. There is no separate worker tool permission ceiling. Workflow authors select tools from the catalog; actual authorization remains at the MCP server/gateway.
