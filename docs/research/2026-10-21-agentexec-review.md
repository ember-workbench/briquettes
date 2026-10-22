# agentexec parser review

Research date: 2026-10-21. Read-only source review; no external code installed or executed.

Status: Evaluation complete; adoption declined for this change. The user chose to retain our own parser and transforms for now.
The evaluation recommendation below records an option, not an instruction to add this dependency. The
[approved design](../superpowers/specs/2026-10-21-http-event-isolation-design.md) governs implementation.

## Finding

**A usable exported multi-provider parser exists.** `github.com/liliang-cn/agentexec` can be used through `NewCodex().NewSession()`, `ParseChunk([]byte)`, `Finalize(ctx, nil, exitCode)`, and `SessionID()`, without calling `BuildCommand` or adopting its PTY/process briquettes. Claude and Gemini use the same interface. Its mapper functions are private, so there is no public “normalize an already-decoded object” function. [Session API][types], [Codex implementation][codex], [Claude implementation][claude], [Gemini implementation][gemini].

This is a credible dependency candidate for a shared provider adapter, rather than grounds for claiming no reusable Go parser exists. It provides common message/tool/terminal/rate-limit event categories and usage/result shapes. Those payloads remain loosely typed and provider-specific; it does not supply a complete application event schema, exact raw capture, HTTP persistence, statistics, or assessment workflow. This is a fit judgment from the inspected interfaces. [Canonical types][types].

## Codex 0.162.1 coverage

Comparison authority is the pinned Rust exec schema, not an older SDK's declarations. [Pinned event definitions][rust].

| Source event/item | agentexec behavior |
| --- | --- |
| `thread.started`, `turn.started` | `agent.message`, role `system`, decoded source object under `raw`; captures thread ID. |
| `turn.completed` | `agent.message`, role `result`, decoded source object; updates usage. |
| `turn.failed` | Sets `Result.Failed`, emits role `error`, extracts nested failure message. |
| `item.started`, `item.updated`, top-level `error` | Generic `agent.message` with source type as role and decoded object under `raw`. |
| Completed `agent_message` | Assistant text; source item ID and other item/envelope fields omitted. |
| Completed `command_execution` | `agent.tool_call`, carrying decoded item including output/status/exit code; no separate canonical tool-result event. |
| Completed reasoning, file change, MCP call, collaboration call, search, todo, item error | Generic `agent.message` with item type as role and decoded item under `raw`. |

The table describes implementation behavior, not missing source retention when the caller stores original records separately. All eight current top-level event variants have a route; the richer item types are accepted generically rather than rejected. Unknown nonempty types also pass through generically. A JSON object with no usable `type` produces no event. [Codex mapper][codex], [source variants and item fields][rust].

Its `Usage` omits cache-write and separate reasoning counts, while Codex 0.162.1 reports both. The mapper adds `reasoning_output_tokens` into `OutputTokens`, ignores `cache_write_input_tokens`, and replaces counts on each completed turn rather than accumulating. Its Codex path does not populate `Usage.Model`. Preserve the five upstream counters independently for application statistics and attach model/prompt/session configuration from the invocation metadata. [Usage type][types], [usage mapper][codex], [upstream usage][rust].

## Capture, failure handling, and adoption boundary

- JSON is decoded into `map[string]any` with ordinary `json.Unmarshal`, so integers pass through `float64` and can lose precision above 2^53. “raw” is a decoded map, not original source bytes. Some recognized paths omit fields; unknown fields otherwise survive in retained maps. Independent original-byte storage avoids archival loss, but cannot make already-rounded normalized counters exact. [JSONL decoder][jsonlines], [Codex mapper][codex].
- Chunks can split a line anywhere; `Finalize` flushes the final unterminated line. CRLF terminators are normalized. There is no buffer/record-size limit, so the caller must bound complete records before feeding the parser. [Line buffer][linebuf].
- Malformed JSON, arrays, and lines not beginning exactly with `{` become `terminal.output`; blank lines disappear. Malformed JSON is not returned as an error. Codex `ParseChunk` and `Finalize` always return nil errors; truncated final JSON becomes terminal text. A caller requiring strict validation must record parse status itself. [JSONL decoder][jsonlines], [Codex entry points][codex].
- `Finalize(fullOutput)` parses the full output only if no chunk was ever fed; after streaming it parses only the buffered tail. A transport/process read failure remains the harness's responsibility. [Finalization helper][internal].
- The command builder has different concerns and can be skipped: for example its Codex builder does not use `Request.Model`, despite that input existing. That defect does not prevent parser-only reuse. [Builder][codex], [request][types].

Recommended evaluation: retain the existing harness/process ownership; send exact original JSON records and invocation metadata over HTTP; store raw and application-normalized records in the API's transaction. Put agentexec behind a narrow application adapter if its shared provider mappings save useful work. Extend/fix usage and richer item normalization (upstream or a pinned fork) and test the boundary against 0.162.1 events. This preserves the option to replace its parser while retaining source history. No broker, shared worker/API filesystem, or terminal-log archive is implied by this recommendation.

## Version and maintenance evidence

The reviewed main commit is [`703a84c93c19d0981d64847f8d5da26bb7892a8f`][commit], committed 2026-10-15. The GitHub releases response listed only [v0.1.1][release], published 2026-06-29; its notes concern Codex 0.141 hooks, not verified compatibility with 0.162.1. Current Codex tests mention CLI 0.149.0 failure recordings and synthetic usage/command frames. These are limited compatibility evidence, not proof of incompatibility. [Tests][tests].

The root module requires Go 1.25 and declares `github.com/creack/pty v1.1.24`; the inspected root parser imports standard-library packages. This repository already declares Go 1.27.1, so the minimum version adds no requirement here. License is MIT, with its notice-preservation requirement. [Module][mod], [local module](../../go.mod), [license][license].

[types]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/types.go
[codex]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/codex.go
[claude]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/claude.go
[gemini]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/gemini.go
[rust]: https://github.com/openai/codex/blob/rust-v0.162.1/codex-rs/exec/src/exec_events.rs
[jsonlines]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/jsonlines.go
[linebuf]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/linebuf.go
[internal]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/internal.go
[commit]: https://github.com/liliang-cn/agentexec/commit/703a84c93c19d0981d64847f8d5da26bb7892a8f
[release]: https://github.com/liliang-cn/agentexec/releases/tag/v0.1.1
[tests]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/codex_test.go
[mod]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/go.mod
[license]: https://github.com/liliang-cn/agentexec/blob/703a84c93c19d0981d64847f8d5da26bb7892a8f/LICENSE
