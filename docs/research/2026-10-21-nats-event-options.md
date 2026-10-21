# NATS options for agent event delivery

Assessed 2026-10-21. Source/code review; no implementation changes or runtime tests.

Status: Alternatives assessment, not implementation instructions. The user chose HTTP delivery without a broker for this change,
while retaining provider transforms, background processing, summaries, generations, and reprocessing. Recommendations below
to adopt JetStream or remove that interpretation pipeline are not the selected direction. See the
[approved design](../superpowers/specs/2026-10-21-http-event-isolation-design.md).

## Requirements and conclusion

Preserve every original Codex JSON event plus supplied prompts/context and worker session/model/lifecycle metadata for API/frontend consumption. Container stdout/stderr go to Grafana; completed terminal archives are unnecessary. Workers and API must not share storage.

**JetStream is a credible replacement for the branch's custom asynchronous event delivery machinery. Core NATS alone is not.** JetStream provides acknowledged storage, consumer positions, replay and redelivery; Core delivery is at most once to currently connected subscribers. [NATS concepts](https://docs.nats.io/concepts/jetstream)

This is an architectural assessment: JetStream can simplify the current design, but a smaller HTTP-to-Postgres append path may still be simpler overall if there is only one central consumer. Do not add JetStream while retaining equivalent queue/dispatch machinery beside it.

## What this branch implements, and what a broker replaces

| Current code | JetStream replacement | Work that remains |
| --- | --- | --- |
| `internal/capture/outbox.go`: files, exclusive lock, atomic writes/fsync, recovery, capacity, pending batches, ack deletion, quarantine | Broker owns accepted-message storage, backlog and replay after publication acknowledgement | Producer storage before broker acceptance, if continuing through outages and surviving worker restart is required |
| `internal/capture/sender.go`: HTTP batch receipts, exponential retries, recursively splitting rejected batches | Publish individual messages with stable IDs and inspect `PubAck`; durable consumer owns downstream delivery retries | Publish errors/timeouts, bounded in-flight messages, retries of unacknowledged publications, invalid-event policy |
| `internal/history/processor.go`: poll `Pending`, transform, reduce sessions, publish | Durable pull consumer delivers new/pending records; acknowledgements after successful processing | Codex interpretation, summaries and any product-required projection/reprocessing behavior |
| `internal/history/postgres/processing.go`: pending-record query and processing state | Consumer progress, ack deadlines, redelivery and retry configuration | SQL transactions, durable application idempotence, indexed queries, generation selection if retained |
| `internal/api/history_stream.go`: each SSE connection repeatedly queries the database | Broker can provide live delivery/notifications and retained replay | HTTP authorization, SSE formatting/heartbeats/cancellation, browser cursors, filtering and gap-free replay/live handoff |

The current `Pending` query selects the oldest pending row without claiming it. `Publish` locks and compares its generation to reject conflicting publication. JetStream can replace dispatch/progress mechanics; it does not replace the SQL transaction that writes application-visible state. These are direct observations from the listed files.

JetStream consumer controls include `AckWait`, `BackOff`, `MaxDeliver`, delayed negative acknowledgements and bounded pending acknowledgements. Plain negative acknowledgement retries immediately; `BackOff` applies to acknowledgement timeouts. There is **no automatic dead-letter queue**: terminal failures need explicit application handling/advisory monitoring; exhausted messages remain in the stream subject to retention. [Acknowledgement/redelivery](https://docs.nats.io/learn/jetstream/acknowledgment), [consumer controls](https://docs.nats.io/learn/jetstream/pull-consumers)

## Three practical shapes

### 1. Worker → HTTP API → Postgres → SSE

Leanest infrastructure: validate and append original envelopes/payloads directly, deduplicate by stable ID, acknowledge after the database transaction commits, expose cursor-based history and SSE. Compute only the summaries needed now. This can remove much of the transform/replacement pipeline without a broker.

It still needs a producer outage policy and, if required, a private durable retry buffer. With an unavailable API, producers must buffer, backpressure or fail visibly. This option is an inference from the current single central ingestion path, not a NATS feature claim.

### 2. Worker → HTTP ingress → JetStream → API consumer → Postgres/frontend

Preserves the originally intended worker HTTP boundary. The gateway validates and publishes, responding only after `PubAck`. API ingestion/projection can restart or lag while the gateway keeps accepting events.

The response now means **accepted by the stream**, not committed to Postgres or already visible in the frontend. A gateway hosted in the same API process still goes down with that API process. A separate ingress is only warranted if this independent availability is needed. [Publication acknowledgement](https://docs.nats.io/learn/jetstream/publishing)

### 3. Worker → JetStream → API consumer → Postgres/frontend

Cleanest broker-based path if worker HTTP is negotiable: workers publish full envelopes; the API consumes, stores/query-indexes and serves the browser. No HTTP delivery batches/receipts and no shared worker/API volume. Workers require broker connectivity and appropriately scoped credentials. Browser access can remain ordinary HTTP/SSE through the API.

For the AI factory's asynchronous event-feed direction, this is the strongest JetStream candidate. Adopt it in place of the current delivery/dispatch modules, rather than merely inserting another hop. Keep HTTP ingress instead if that network boundary is an explicit requirement. Neither choice requires replacing Temporal orchestration.

## Boundaries to design explicitly

- **Storage acknowledgement:** `PubAck` confirms stream storage, not consumer receipt/processing or a database commit. Consume → idempotent SQL transaction → commit → ack. A crash after commit but before ack causes redelivery; a database unique event ID must handle it. Broker delivery guarantees do not make Postgres effects exactly once. [Publishing](https://docs.nats.io/learn/jetstream/publishing)
- **Deduplication:** stable `Nats-Msg-Id` suppresses repeat publications only within the configured duplicate window (default two minutes), not forever. Keep application-level durable idempotence for delayed retries/replay. [Publishing](https://docs.nats.io/learn/jetstream/publishing)
- **History retention:** use `LimitsPolicy` for a retained event log, with deliberate time/size and full-stream behavior. `WorkQueuePolicy` removes a message when a consumer acknowledges it; `InterestPolicy` can remove messages without consumers. Neither is the right default for replayable agent history. [Retention policies](https://docs.nats.io/learn/jetstream/retention-policies)
- **Viewers:** clients sharing one durable consumer divide the messages between them. Independent viewers need independent read positions or an API fan-out design; one shared processing consumer is not a broadcast feed. [Consumers and positions](https://docs.nats.io/concepts/jetstream)
- **Ordering:** retain event identity and per-session source sequence. Stream sequence expresses broker acceptance order, which retries/concurrent publishers can change. Async publish acknowledgements must all be checked. [Advanced publishing](https://docs.nats.io/learn/jetstream/advanced-publishing)
- **Worker outages:** a remote broker cannot retain bytes it never received. `nats.go` reconnect buffering is bounded in-process memory, not a disk spool. JetStream removes the need to retain data locally *after* confirmed broker acceptance; durable offline production still needs private worker persistence or explicit backpressure. [Go client options and writer buffer](https://github.com/nats-io/nats.go/blob/main/nats.go)
- **Large events:** NATS defaults to a 1 MiB payload; this is configurable, with values above 8 MiB discouraged. It therefore does not eliminate large-event design. Raise the limit deliberately for ordinary events and provide chunking/reassembly or broker/API-owned object content for exceptional payloads, preserving the entire logical event. No shared files are needed. [Server configuration](https://docs.nats.io/reference/config), [payload limit](https://docs.nats.io/reference/config/max_payload), [exact default](https://github.com/nats-io/nats-server/blob/main/server/const.go)
- **Durability/operations:** one file-backed server is easy to run locally; availability through node loss requires replication (commonly three nodes/replicas), storage, monitoring and backups. File-backed `PubAck` is not automatically per-message fsync: the documented default sync interval is two minutes, with `always` available at a throughput cost. Choose the failure guarantees consciously. [Node loss](https://docs.nats.io/learn/jetstream/surviving-node-loss), [JetStream config](https://docs.nats.io/reference/config/jetstream/), [sync interval](https://docs.nats.io/reference/config/jetstream/sync_interval)

## Recommendation

The user's concern is substantiated: the branch contains substantial code for responsibilities JetStream already supplies. If durable asynchronous delivery, replay and future independent event consumers are part of the factory direction, prefer JetStream for that responsibility now; retain a thin producer, a small API consumer and product-specific queries/streaming. Keep Postgres where relational job/session queries and transactional state are useful. A stream can own raw history within its retention window, but removing the current database history model requires a separate API/query/retention redesign.

If only a single API-backed frontend feed is required for the foreseeable future, simplify to direct HTTP append plus Postgres/SSE instead. Either option is better than maintaining a broad custom event-processing platform by default. First remove terminal archives/shared-file fallbacks and clarify which projection/reprocessing features have actual consumers; changing the transport alone does not remove that product complexity.
