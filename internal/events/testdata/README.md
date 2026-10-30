# Codex event fixtures

Representative JSONL conforms to the event declarations shipped in
`@openai/codex-sdk@0.162.1`, matching the CLI pinned by this repository's image.
The fixture is synthetic, contains no model invocation, and preserves the
declared optional/required command, file-change, MCP result and usage fields.

Verified against `dist/index.d.ts` from the official npm package, tarball SHA-1
`ddd70c2c7d7a40cf7f34c715f355f74708d36a11`. The installed development CLI is
0.163.0 and is not used as this fixture's protocol authority.

The [official non-interactive documentation](https://learn.chatgpt.com/docs/non-interactive-mode)
explains the JSONL stdout stream; it does not establish the schema for an older
pinned release. Preserve unknown records for later processing.

The collaboration wait cases in `../codex_collaboration_test.go` are minimized
from captured 0.162.1 `collab_tool_call` records, with thread IDs replaced.
They preserve the observed null prompt, empty agent states, and receiver list;
the failed-status case is synthetic and checks tool error rendering.

## Claude fixture

`claude-2.1.287.jsonl` is synthetic, contains no real model invocation, and covers
CLI init, complete assistant text/thinking/tool-use blocks, user tool results,
terminal structured output and authoritative usage. The installed CLI reports
2.1.287, matching the image pin. Its `--help` verifies stream-json, verbosity,
explicit settings/MCP selection and effort flags.

Message/block/result field shapes follow Anthropic's official
[SDK message definitions](https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/types.py)
and [parser](https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/message_parser.py).
These are reference definitions, not a captured trace or a claim to verify every
field in the pinned CLI. The fixture intentionally includes multiple blocks and
a JSON integer larger than JavaScript's exact numeric range. Only complete CLI
records are requested; partial SSE/stream_event records are not interpreted.

The `system/thinking_tokens` progress record was added from a minimized real
Claude 2.1.287 / GLM review trace. It is recognized without emitting a timeline
event or counting estimated tokens as authoritative usage; its original remains
available for inspection. Other unknown system subtypes remain unsupported.
