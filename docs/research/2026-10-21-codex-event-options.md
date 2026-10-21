# Codex event integration options

Research date: 2026-10-21. Scope: the current branch's Codex integration, existing parsers/SDKs, and alternatives to a bespoke
durable event-processing subsystem. No implementation code was changed.

Status: Historical assessment, not implementation instructions. This initial package survey was incomplete; the subsequent
[agentexec review](2026-10-21-agentexec-review.md) establishes that an exported multi-provider parser is available. The user chose
to retain our own parser for now. Suggestions below to simplify away background processing or persisted interpretation were not
adopted. The [approved design](../superpowers/specs/2026-10-21-http-event-isolation-design.md) governs implementation.

## Recommendation

Keep `codex exec --json` for the current bounded, noninteractive worker jobs. Send event **bytes**, including large bodies, over the
API boundary and retain them in server-owned storage. Keep a small Go adapter that extracts the fields needed by the UI and usage
summaries, grounded in the pinned CLI's Rust event definitions. Existing SDKs can inform or eventually replace that adapter, but
none of the inspected Go packages is an obvious drop-in improvement today.

Treat the storage/transport correction separately from adopting a new Codex runtime. PostgreSQL-backed history with cursor replay
and ordinary HTTP/SSE is a reasonable baseline; a queue or broker becomes justified by concrete delivery, throughput, or
independent-consumer requirements. These are architectural judgments based on the evidence below, not vendor requirements.

## What the repository already does

- [The harness](../../internal/harness/codex.go) runs `codex exec --json`, with a
  worker-local temporary answer file. That temporary file is a CLI integration
  detail; it need not be shared with the API.
- [The Dockerfile](../../Dockerfile) pins CLI **0.162.1**.
- [The framer](../../internal/capture/framer.go) separates JSONL records while
  retaining original bytes and line endings. Large records spill to temporary
  disk. This is framing and lossless capture, distinct from understanding Codex
  event semantics.
- [The transformer](../../internal/history/codex_transform.go) decodes only event
  type, item ID/type, and usage. It retains raw payloads and maps a few provider
  item names into application names. It is a relatively small semantic adapter;
  the larger complexity lies in the surrounding capture, ingestion, processing,
  replay, and projection lifecycle.
- [Fixture documentation](../../internal/history/testdata/README.md) explicitly
  cites `@openai/codex-sdk@0.162.1` declarations as its authority and describes the
  fixture as synthetic. There is evidence that the implementation consulted an
  existing SDK's types. This does not prove other packages were evaluated.

## Official interfaces and a concrete compatibility gap

Official OpenAI documentation describes `exec --json` as a JSONL stdout stream, with thread, turn, item, and error events. It is
suitable for the existing noninteractive integration. [Non-interactive mode](https://learn.chatgpt.com/docs/non-interactive-mode).

The strongest protocol authority for this image is the **release-tagged Rust emitter model**, rather than today's docs or the
installed development CLI. At `rust-v0.162.1`, `ThreadItemDetails` includes `collab_tool_call`, command status includes `declined`,
file-change status includes `in_progress`, and web-search items include action/results data. [Pinned Rust exec event
definitions](https://github.com/openai/codex/blob/rust-v0.162.1/codex-rs/exec/src/exec_events.rs).

At the same tag, the TypeScript SDK's `ThreadItem` union omits collaboration items and those additional command/file status cases;
its search type is also narrower. The current Go transformer follows that narrower item list and returns `ErrUnsupported` for
collaboration items. Raw preservation permits later interpretation, but those events do not get a normalized application event. This
is a concrete reason synthetic fixtures based only on npm declarations are incomplete protocol coverage. [Pinned TypeScript item
definitions](https://github.com/openai/codex/blob/rust-v0.162.1/sdk/typescript/src/items.ts).

The tagged SDK event definitions include cache-write and reasoning token usage. The repository's use of optional token counts is
useful for preserving unknown versus reported values across versions. [Pinned TypeScript event
definitions](https://github.com/openai/codex/blob/rust-v0.162.1/sdk/typescript/src/events.ts).

## Options

| Option | What it supplies | Fit and tradeoff |
| --- | --- | --- |
| Small Go adapter over `exec --json` | Standard JSON decoding plus application mapping | Best near-term fit; keep the decoder narrow, retain unknown/raw records, and test against the pinned Rust protocol. Application projections remain application code. |
| Official TypeScript SDK | Process management, typed streamed events, thread resume, structured final output | Stronger upstream ownership; introduces a Node worker adapter and Go/Node boundary. It does not solve event delivery to this API. |
| Community Go exec SDK | Go process wrapper and typed event stream | Real package exists, but inspected implementation has important capture and compatibility limitations; evaluate/fix before adopting. |
| Codex app-server with generated types or community Go client | Bidirectional JSON-RPC, thread/turn APIs, streamed deltas, approvals and interruption | Consider when interactive control becomes a product requirement. Larger runtime migration than needed to repair HTTP ingestion. |

### Official TypeScript SDK

`@openai/codex-sdk` is an official server-side Node library; official documentation currently lists TypeScript and Python libraries,
and does not establish an official Go Codex SDK. The general OpenAI API Go client should not be confused with a local Codex CLI
client. [Codex SDK documentation](https://learn.chatgpt.com/docs/codex-sdk).

The TypeScript implementation wraps the CLI and exchanges JSONL; `runStreamed()` returns an async event generator. It reduces
bespoke process handling if the worker integration moves to Node. [Official SDK
README](https://github.com/openai/codex/blob/main/sdk/typescript/README.md).

At the pinned release, its parsing is `JSON.parse(...) as ThreadEvent`; the cast is not exhaustive runtime schema validation.
`run()` assembles completed items, the last agent message, and usage. Adopting it still leaves raw retention, delivery retry, HTTP
ingestion, and application summaries to this application. [Pinned thread
implementation](https://github.com/openai/codex/blob/rust-v0.162.1/sdk/typescript/src/thread.ts).

### Community Go exec SDK: `agentserver/codex-agent-sdk-go`

This is a real public repository, not an official OpenAI package. Its README describes a pre-1.0 TypeScript port, Go 1.22+, and
testing against CLI >=0.125.0. The inspected repository page showed 23 commits. This is limited maturity evidence, not proof of
production readiness or continued support. [Repository and README](https://github.com/agentserver/codex-agent-sdk-go).

Actual source inspection found:

- `parseEvent` is unexported, so this is not a standalone decoder for the
  server's existing raw-event processing seam. Its usage struct lacks
  `cache_write_input_tokens`. [Event implementation](https://github.com/agentserver/codex-agent-sdk-go/blob/main/events.go).
- Its item list follows the older SDK surface, including unknown-item retention
  but no typed collaboration support. Known item decoding drops fields absent
  from its structs. [Item implementation](https://github.com/agentserver/codex-agent-sdk-go/blob/main/items.go).
- It launches `exec --experimental-json`, caps scanner tokens at 4 MiB, does not
  check `Scanner.Err()` in the inspected scanner loop, and sends to its events
  channel without a context-aware select. A malformed record kills the child.
  These are material disadvantages for lossless capture and bounded cancellation.
  [Process implementation](https://github.com/agentserver/codex-agent-sdk-go/blob/main/exec.go).

No release guarantee or verified compatibility with this repository's exact 0.162.1 runtime was established. This candidate is
useful prior art; it is not the recommended immediate dependency.

### App-server and Go bindings

App-server is a different protocol from exec JSONL: JSON-RPC requests and notifications use methods such as `thread/start`,
`turn/start`, and `item/agentMessage/delta`. Official documentation supports generating TypeScript and JSON Schema artifacts from
the **specific CLI version**. A Go generator can consume those schemas, but this does not provide exec JSONL bindings and does not
remove transport/lifecycle responsibilities. Keep app-server inside the worker isolation boundary and forward application events to
the API. [App-server documentation](https://learn.chatgpt.com/docs/app-server).

A concrete Go app-server client was inspected:

- **`pmenglund/codex-sdk-go`:** stdio app-server client, generated protocol and
  RPC packages, streaming/approval/thread support. Its repository page showed
  81 commits and no GitHub releases; Go requirement is 1.26.9.
  [Repository](https://github.com/pmenglund/codex-sdk-go),
  [release page](https://github.com/pmenglund/codex-sdk-go/releases),
  [module](https://github.com/pmenglund/codex-sdk-go/blob/main/go.mod).
  Its checked-in generated protocol identifies Codex **0.163.0**, and the client
  checks CLI major/minor compatibility. Using it unchanged with 0.162.1 can fail
  that check. Regenerate/pin compatible artifacts or deliberately upgrade and
  validate; do not simply disable version checks.
  [Protocol metadata](https://github.com/pmenglund/codex-sdk-go/blob/main/protocol/metadata_gen.go),
  [client compatibility check](https://github.com/pmenglund/codex-sdk-go/blob/main/codex.go).
  Its generator exports upstream app-server schemas and uses
  `atombender/go-jsonschema` plus union/manual-type handling. Generated Go types
  therefore still require maintenance beyond running a generic generator.
  [Generator](https://github.com/pmenglund/codex-sdk-go/blob/main/internal/codegen/main.go).

Repository metadata confirmed the inspected community repositories were public and not archived. Precise last-maintained dates and
tagged release histories were not established; cached web pages and commit counts do not prove maintenance cadence. No package was
installed or executed for this assessment.

## Event delivery does not require an event framework

For the current architecture, a simpler design can durably append raw records and advance the small set of required summaries in one
API-owned PostgreSQL transaction, then serve history/SSE by durable cursor. HTTP requests should carry the record bytes, with
idempotency keys and an explicit acknowledged boundary. Use a worker-local bounded spool only if restart/outage survival is
required; the API must not read that spool or a worker path. These are design options, not a claim that the existing implementation
already provides them.

PostgreSQL `NOTIFY` can reduce polling latency by announcing newly committed history. Notifications are delivered to listening
sessions, payloads are small, and delivery is transaction-sensitive. Use it as a wake-up hint while reading durable rows by cursor,
not as the event history itself. [PostgreSQL NOTIFY](https://www.postgresql.org/docs/current/sql-notify.html).

If asynchronous projection work eventually needs queue semantics, **River** is an established PostgreSQL job-queue option. It could
replace bespoke job claiming and retries; it does not replace domain event schemas or the UI history API. Adding it now is
unnecessary if projection is cheap enough to run during ingestion. [River repository](https://github.com/riverqueue/river).

NATS JetStream supplies durable streams, replay and acknowledged consumers if independent consumer scaling becomes a real
requirement. It adds an operational subsystem and is unnecessary merely to separate API and worker filesystems. [JetStream
documentation](https://docs.nats.io/concepts/jetstream).
