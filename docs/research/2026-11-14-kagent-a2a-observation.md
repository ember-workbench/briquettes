# kagent v1.0 A2A observation and Briquettes responsibilities

Investigated 2026-11-14 against kagent tag `v1.0.0`, commit
`a08cde76ad6482dd758a4220b14213d79185ac30`. This is source/documentation
research, not a test of the user's installed cluster. No product changes.

## Findings

- The public gateway supports send/stream, get/list/cancel, and subscription.
  A2A `contextId` identifies a kagent Session; task IDs identify turns. Losing an
  observation connection does not cancel execution. Persisted reads do not need
  to wake the runtime. [Gateway contract](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/a2a-gateway.md)
- Codex and Claude share an A2A execution sink that emits text deltas as artifact
  updates and tool calls/results as separate artifacts. A tool event ends the
  contiguous text artifact. Tool parts carry call identity, name, arguments or
  response and canonical `function_call` / `function_response` metadata.
  [Execution sink](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/harness/runtime/a2a/executor.go),
  [public metadata contract](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/a2a-metadata.md)
- Checked-in e2e tests assert tool calls/results in both live streams and later
  `GetTask` results for Codex shell/MCP tools and Claude Bash/Read/MCP tools.
  These are inspected tests, not tests run during this investigation.
  [Codex tests](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/test/e2e/codex_interaction_test.go),
  [Claude tests](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/test/e2e/claude_interaction_test.go)
- kagent's own browser client already consumes A2A for conversation history and
  streaming. It calls `ListTasks` with artifacts included, recognizes text,
  tool calls, tool results, and schema-bound structured output, and reconnects
  through `SubscribeToTask` without resending the message.
  [Browser A2A client](https://github.com/kagent-dev/kagent/blob/v1.0.0/ui/src/api/chat/a2aGrpcChatClient.ts)
- Canonical timeline metadata orders messages and artifacts. Runtime-specific
  metadata is deliberately discarded; consumers should use A2A fields and
  kagent's public keys. There is no event cursor or guarantee of replaying all
  historical token events. Persisted conversation content and current task state
  are distinct from an exact wire-event archive.
  [Metadata](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/a2a-metadata.md),
  [reconnect semantics](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/a2a-gateway.md#reconnect-and-client-behavior)
- The HITL extension supports tool approvals, questions, and nested-agent pauses.
  Clients must negotiate it to answer pauses.
  [HITL contract](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/human-in-the-loop.md)

## With or without tool details

The typed parts provide enough information for Briquettes to offer a text-only view
or a view with tool calls/results. I did not find a public A2A request switch
that suppresses tool events server-side. Treat filtering as presentation unless
a live installation or additional source establishes such a switch. kagent also
has MCP transcript helpers with summaries and individual-tool inspection; those
are distinct from an A2A streaming filter.
[MCP transcript implementation](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/mcp/transcript.go)

## Implications for Briquettes (proposals)

- Keep flow definitions, input/result bindings, routing, execution identity,
  deadlines, and the dashboard's per-step-visit tabs.
- Map each remote invocation to its Agent, Session/context ID, and task ID.
  One tab per orchestrated step visit can contain its retained conversation and
  live A2A artifacts. Automatic separate tabs for internal subagents are not
  established by this research.
- Replace native CLI output collection/parsers with an A2A adapter. Preserve a
  presentation projection as needed, rather than duplicating kagent's native
  runtime/session machinery.
- Retire Briquettes workspace transfer/save/restore and local agent session ownership
  under the user's chosen model. Git checkout/publication become agent
  instructions; later steps receive relevant Git references through outputs.
- Reconsider the current raw-record archive/reprocessing system separately:
  relying on kagent history changes the evidence retained. Briquettes's durable flow
  state still needs to survive restarts even if transcripts remain in kagent.
- Resume observing an existing task after disconnect/restart. A transport failure
  must not automatically rerun a job that may already have pushed code.
- See the companion structured-output investigation for the significant
  harness restriction: built-in schema enforcement is not universal.

## Remaining verification

A focused read-only observation of a real task should confirm the installed
harness, emitted tool payloads, history after reconnect, nested-agent visibility,
and retention behavior. A separate controlled execution would be needed to prove
Git credentials, tool availability, and an end-to-end BMAD job. Those have not
been tested here.

## Implementation compatibility note

Briquettes now pins kagent's official Go client to the v1.0.0 release commit and
uses `GatewayClientSet.A2A.ForAgent` for gRPC execution. That module requires Go
1.27.3. Agent Cards use the upstream A2A HTTP resolver: kagent v1.0.0 emits an
empty skills list, while A2A Go v2.7.0's gRPC card converter rejects empty skills.
This avoids fabricating card data or duplicating gateway routing.
[Pinned kagent card construction](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/agentcard.go),
[A2A converter](https://github.com/a2aproject/a2a-go/blob/v2.7.0/a2apb/v1/pbconv/from_proto.go).
Local wire tests cover the actual official client and an empty-skills HTTP card;
the live Temporal smoke uses fake agents. No installed-kagent compatibility run
has been performed.
