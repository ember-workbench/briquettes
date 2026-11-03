# Execution state and output

Use the dashboard to follow a task, or read the same state and recorded output
through the API. This guide explains what that view tells you. The
[workflow contract](workflow-contract.md) defines how executions run.

## Dashboard

Open Briquettes, select a repository, and choose an execution. **New execution**
shows the inputs declared by the selected workflow.

The activity view shows observed steps and attempts, including retries and
pending work. It does not predict future steps. Output tabs group agent messages
by step visit, such as `implement-1` or `review-1`; retries share a tab.

Scroll up to pause following output; **Jump to latest** resumes it. The browser
remembers each tab's reading position. The visible window retains 2,000 events
and labels omitted earlier entries; **Jump to top** does not fetch older output.

Output is recorded agent activity, not an interactive terminal. Messages and
tool results appear when the provider publishes them. Warnings indicate missing
or incomplete observations; an accepted agent answer does not establish that all
output has arrived.

## Identity and contracts

An execution has a stable `execution_id`. Each entry into a configured step is
one **visit**, with a persisted ID. Activity retries stay in that visit; feedback
routes can create another visit. Attempts, capture sessions, and events refer to
these persisted IDs, including after upstream Temporal history expires.

Agent conversation identity is separate from capture-session identity. Resuming
a conversation does not combine the output records of different attempts or
configured steps.

Session `capture_status` is `capturing`, `complete`, or `incomplete`, independent
of the agent's lifecycle state. Execution `observation_status` describes overall
observation completeness. A business activity can finish before its visit:
workspace visits wait for manager Save to succeed. Transfer retries and native
Temporal session management do not create extra business visits.

## Reading events

The [OpenAPI contract](../api/openapi.yaml) defines all routes and filters.
The main reads for an execution are:

| Route under `/api/executions/{id}` | Returns |
| --- | --- |
| `/detail` | State, ordered visits, attempts, sessions, and pending work |
| `/events` | Cursor-paged agent/worker output |
| `/events/stream` | State and output on one SSE connection |
| `/source-records/{record}` | Agent/worker original bytes or their artifact reference |
| `/artifacts/{artifact}` | Streamed original/report bytes |

Every stream connection starts with a fresh `execution-state` snapshot.
These frames have no SSE `id` and do not advance the output cursor.
`agent-output` frames carry publication cursor IDs. Resume strictly after
`Last-Event-ID`, or use `cursor` when that header is absent. State snapshots can
be coalesced; output cursors describe feed order, not workflow chronology.

Temporal originals and correlation metadata are internal. Browser source
inspection exposes agent/worker originals. Unsupported native formats retain
their original evidence without claiming successful interpretation.

## Ordering

Visits follow execution occurrence order, using persisted visit relationships
and collected evidence. Attempts retain their activity's attempt order.
Publication cursors and ingestion times do not establish the workflow journey.
Missing evidence can leave gaps; the API does not invent visits.

Reprocessing can change the selected interpretation of an original while
preserving its stored bytes and canonical visit IDs. Only the selected processing
generation contributes to the displayed state.

## Configuration

The API requires `DATABASE_URL` and uses `API_TOKEN` for collection and protected
operations. Workers publish with `API_SERVICE_URL` and `API_SERVICE_TOKEN`, whose
value must match `API_TOKEN`. Compose supplies these settings; see the
[local setup](../README.md#run-the-demo-locally).

Without an API token, public reads/submission remain available, protected
operations return 503, and event collection is disabled. Incorrect credentials
return 401. Execution reads, prompts, output, and artifacts are public to anyone
who can reach the API. Workers have no application database credentials.

## Reprocessing

Run `events-reprocess --record ID` for one retained original, or
`events-reprocess --all` for all originals. The command uses the API's database
configuration and queues reinterpretation without creating new originals.
For backup and restore requirements, see [operations](operations/storage-and-recovery.md).
