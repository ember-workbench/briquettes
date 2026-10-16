# Local software factory: Go + Temporal + Codex / Claude

A small factory with separate Go services for HTTP/A2A ingress, orchestration,
coding, and review. The coder and reviewer invoke the existing Codex or Claude
Code harness; this project does not implement another model/tool loop.

```text
curl / Go client / A2A client
             |
             v
         API ingress ------> Temporal (durable workflow + task queues)
                                 |
                           orchestrator worker
                                 |
                      coder -> reviewer -> approved patch
                        ^          |
                        +-- feedback, up to max_rounds
```

The included project is deliberately small: a Go `Slugify` function that needs
implementing. Each job gets its own Git repository in a Docker volume. The
reviewer reads a copy of the candidate, restores the original acceptance test
from the image, and runs it. The test and function live together in `demo/`;
`go.work` exposes both modules to Go editors.
The result is a local commit and downloadable patch. Nothing is pushed, merged,
or deployed.

## Start with real agents

Start Docker Desktop or OrbStack. Copy the settings if you don't already have a
`.env`, then edit it:

```sh
cp -n .env.example .env
```

The included `.env` is configured for **Codex coder + Codex reviewer** through
`https://service-01.example.invalid/llm/codex/v1`, with a placeholder key. You do not
need to supply OpenAI or Anthropic credentials for this gateway. Both roles use `gpt-6.1-sol`; change `CODER_MODEL` and `REVIEWER_MODEL`
to select another model offered by the gateway.

Codex is configured with an explicit custom Responses API provider, including
the `/v1` prefix. `/llm/ollama` is not used by these workers.

To use Claude instead, select `claude` for either backend and configure
`ANTHROPIC_API_KEY` and optionally `CLAUDE_BASE_URL` for an Anthropic-compatible
provider. To call OpenAI directly, set `CODEX_BASE_URL=https://api.openai.com/v1`
and replace `CODEX_API_KEY` with your API key.

```sh
docker compose up --build -d --wait
docker compose run --rm client --wait
```

The client shows progress and prints the result, including commit SHA, reviewer
feedback, each round, and a `patch_url`. Live runs use your configured gateway.

Open:

- Factory API: <http://localhost:8000>
- Temporal UI and execution history: <http://localhost:8233>
- A2A agent card: <http://localhost:8000/.well-known/agent-card.json>

Compose starts four distinct executables: `api`, `orchestrator`, `coder`, and
`reviewer`. There is no role switch. They share a build image; coder and reviewer
choose their CLI backend using configuration. All four connect to Temporal over
gRPC at `temporal:7233`; they do not call one another over HTTP.

## See the pipeline without credentials

This mode exercises the same Temporal workflow and filesystem activities, but
uses a deterministic fake agent instead of calling a model. Its first candidate
intentionally fails acceptance; the second fixes it so you see a revision cycle.

```sh
CODER_BACKEND=mock REVIEWER_BACKEND=mock docker compose up --build -d --wait
docker compose run --rm client --wait
```

To switch back, configure credentials and run `docker compose up -d --wait`
without those overrides. Existing jobs retain their completed results; submit a
new job to try the changed configuration.

## Start a job over HTTP

```sh
curl -fsS http://localhost:8000/jobs \
  -H 'Content-Type: application/json' \
  -d '{
    "job_id": "slug-demo-1",
    "task": "Implement Slugify in slugify.go according to the README.",
    "max_rounds": 3
  }'
```

This returns HTTP 202 immediately. Poll:

```sh
curl -fsS http://localhost:8000/jobs/slug-demo-1
```

Once complete, `result.outcome` is `approved` or `changes_requested`. A workflow
that finishes its review budget is completed even if the final candidate wasn't
approved. Infrastructure or harness failures instead fail the workflow after its
activity retry policy is exhausted; inspect Temporal UI and worker logs.

Download the patch using the round in the result, for example:

```sh
curl -fsS http://localhost:8000/jobs/slug-demo-1/artifacts/round-1.patch -o candidate.patch
```

Cancel a running job:

```sh
curl -fsS -X POST http://localhost:8000/jobs/slug-demo-1/cancel
```

A `job_id` is an idempotency key: repeated submissions address the original job,
even if the new body differs. Omit it to generate a fresh ID, or change it to run
again. Temporal's configured history retention bounds this deduplication window.

## Start the same flow over A2A

Use the bundled Go client:

```sh
docker compose run --rm client --a2a --wait
```

Or submit A2A 0.3 JSON-RPC directly:

```sh
curl -fsS http://localhost:8000/a2a \
  -H 'Content-Type: application/json' \
  -d '{
    "jsonrpc": "2.0",
    "id": "submit-1",
    "method": "message/send",
    "params": {
      "message": {
        "kind": "message",
        "messageId": "slug-a2a-1",
        "role": "user",
        "parts": [{"kind": "text", "text": "Implement Slugify according to the README."}]
      },
      "configuration": {"blocking": false},
      "metadata": {"factory": {"max_rounds": 3}}
    }
  }'
```

Take the task ID from `result.id`, then poll it:

```sh
curl -fsS http://localhost:8000/a2a \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":"poll-1","method":"tasks/get","params":{"id":"TASK_ID"}}'
```

`tasks/cancel` uses the same parameters and requests cooperative cancellation;
poll to observe the terminal state. Reusing `messageId` deduplicates submission.

The official A2A Go SDK handles JSON-RPC and protocol types on both sides.
Our Temporal-backed adapter supports this async A2A 0.3 subset: `message/send`, `tasks/get`, and
`tasks/cancel`. It doesn't support streaming, push notifications, multi-turn
input, or blocking requests. Final A2A artifacts contain the factory report and
patch URL. A2A is an ingress adapter, not the internal task transport.

## What Temporal does here

Temporal stores workflow history and distributes activities to the coder and
reviewer task queues. The orchestrator is ordinary Go workflow code, not an LLM.
Completed activity results are recorded in Temporal history. There are no
manual heartbeats: a lost activity is detected by its 15-minute execution timeout. An incomplete activity may execute again; each
retry uses a fresh workspace based on the last completed candidate. There is no
custom task queue, completion-receipt cache, or file-lock scheduler.

Temporal does not accept arbitrary webhooks or subscribe to NATS subjects by
itself. This API is the ingress adapter: it calls `ExecuteWorkflow`. A webhook
handler or NATS consumer would do the same thing, using an upstream event ID as
the workflow ID and acknowledging delivery after Temporal accepts it. No NATS
server is needed for this example.

Temporal history and candidate repositories persist across `docker compose down`
and worker restarts. This doesn't resume a killed harness midway through its
conversation: an interrupted activity can rerun and repeat model calls. Completed
activity results are reused by Temporal during workflow replay. Candidate files
must remain available in their Docker volume.

## Configuration and boundaries

- `CODEX_BASE_URL` must expose the OpenAI **Responses API**. The original Ollama
  **Chat Completions** endpoint isn't a drop-in replacement.
- `CLAUDE_BASE_URL` must expose the Anthropic **Messages API**.
- API keys are supplied through `.env`; host login files are not mounted.
- The demo uses non-root Docker containers as the Codex execution boundary
  (`CODEX_EXTERNAL_SANDBOX=true`). Set it to `false` to use Codex's nested sandbox
  if your Docker environment supports it. No host project or Docker socket is
  mounted. This is a local trusted-workload demo, not isolation for hostile code.
- Claude's coder gets read/write/edit tools; its reviewer gets read/search tools.
  The worker runs acceptance checks, so Claude doesn't need shell access here.
- The reviewer's candidate volume is read-only. Review scratch files and harness
  logs live separately. Coder logs live beside the candidate repositories.
- Temporal runs its SQLite-backed development server with persistent storage.
  All published ports bind to localhost. The API is unauthenticated for local use.
- Factory history and patches may contain code or task details. Keep credentials
  out of tasks and repositories.

To target your own project, replace `demo/` (including its acceptance test) and rebuild. The
current API intentionally starts jobs on this bundled project; it does not clone
arbitrary remote repositories or open PRs. Add required build tools to the image
when expanding beyond a standard-library Go project.

## Service boundaries in the code

Start at the `main.go` for the container you want to understand. Each entry point
wires only that service; there is no shared startup dispatcher or combined
coder/reviewer activity struct.

| Container | Entry point | Implementation | Responsibility |
| --- | --- | --- | --- |
| API | `cmd/api/main.go` | `internal/api/` | HTTP/A2A handlers and Temporal submit/query/cancel client |
| Orchestrator | `cmd/orchestrator/main.go` | `internal/orchestrator/workflow.go` | Durable code → review → revise or finish decisions |
| Coder | `cmd/coder/main.go` | `internal/coder/` | Coding prompt, candidate workspace, harness invocation, Git commit and patch |
| Reviewer | `cmd/reviewer/main.go` | `internal/reviewer/` | Review prompt, acceptance checks and independent harness review |
| Client | `cmd/submit/main.go` | `cmd/submit/` | Submit and poll over HTTP or A2A |

Service packages do not import one another. The API starts the workflow by its
stable name, and the orchestrator schedules activities by their stable names.
These names and task queues live in `internal/contracts/temporal.go`; the messages
passed between services live alongside them. Keeping those names unchanged also
preserves compatibility with existing Temporal histories.

Only three packages are shared:

- `internal/contracts/`: message types, job validation, and Temporal names; no SDK dependencies.
- `internal/harness/`: Codex/Claude CLI adapters and their configuration, used by coder and reviewer.
- `internal/workspace/`: the file-copy helper used to prepare coding and review workspaces.

The orchestrator never runs a harness or accesses a repository. The API never
executes workflows or activities. Coder and reviewer own their own prompts and
dependencies. Candidate files cross the service boundary through the shared
Docker volume; Temporal carries candidate paths, commits, and review results.

Temporal provides history storage, task queues, replay, timeouts, cancellation,
and activity retries. It does not implement our business transitions, Git
operations, or coding harness invocation. Codex and Claude provide the model/tool
loops; our Go code does not interpret or execute individual model tool calls.

Fiber could replace the plain HTTP routing without changing the workflow or
activities. Its handlers would call the same `api.Jobs` application
boundary. An HTTP framework, a durable workflow runtime, and a coding harness
have separate responsibilities.

Comments explain these boundaries at the package and function level, including
what happens after crashes and what an activity retry can repeat.

Temporal supplies the 15-minute activity timeout and up to two attempts. The
application does not add heartbeat loops, custom process-group management,
completion-receipt caching, file locks, or another startup retry loop. Cancelling
a workflow requests cancellation; without activity heartbeats, the current
harness invocation may continue until it finishes or its activity deadline expires.

```sh
docker compose logs -f coder reviewer orchestrator
# Pause a worker, submit a job, then start it again to observe queued work:
docker compose stop coder
docker compose start coder
# Stop containers while retaining data:
docker compose down
# Delete local job history and artifacts too (destructive):
docker compose down -v
```

The client can also run on your host:

```sh
go run ./cmd/submit --wait
```

References: [Official A2A Go SDK](https://github.com/a2aproject/a2a-go/tree/v0.3.15),
[Temporal Go SDK](https://docs.temporal.io/develop/go),
[Temporal local Compose example](https://github.com/temporalio/samples-server/blob/main/compose/docker-compose-dev.yml),
[Codex non-interactive mode](https://learn.chatgpt.com/docs/non-interactive-mode),
[Claude programmatic execution](https://code.claude.com/docs/en/headless).
