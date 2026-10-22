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
