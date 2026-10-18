# Configurable software factory

A small Go application for serial, YAML-defined workflows on Temporal. HTTP and
A2A submit jobs; ordinary activities handle Git and GitHub CI; selected steps run
Codex or Claude with workflow-defined instructions.

Start with [How briquettes works](docs/how-it-works.md) for architecture,
workflow, and recovery diagrams, plus the boundaries between retries, sessions,
and persistent workspaces.

The [software-change workflow](config/workflows/software-change.yaml) runs:

```text
checkout coder → code + commit → push → PR → GitHub CI → checkout reviewer → review → approved
                      ↑                       │                              │
                      └── actionable feedback ┴──────────────────────────────┘
```

Revisions are bounded. Infrastructure failures retry only the failed activity;
coding and review retries do not repeat checkout. Coding revisions reuse the working
branch; each candidate reaching review has its own checkout step. CI inspections return pending and the
workflow waits using durable Temporal timers. The CI activity inspects reported check runs, suites, and commit statuses for
the exact candidate SHA. Absent or unfinished checks remain pending; all
reported checks must succeed. This simple gate cannot detect expected checks
that GitHub has not reported.

[Platform triage](config/workflows/platform-triage.yaml) reuses the coder worker
for a report-only workflow, without requiring a repository. New operations are
ordinary typed Go activities added to the explicit operation registry.

The bundled `config/` files remain complete standalone defaults for local and
Compose use. Homelab independently owns its deployment configuration and mounts
it read-only; the application has no dependency on that repository.

## Run with real agents

Copy `.env.example` to `.env` if needed. The intended Codex gateway is
`https://service-01.example.invalid/llm/codex/v1`; the default Git rewrite points at
`https://service-01.example.invalid/git/`. Set `GIT_PROXY_BASE_URL` with a trailing
slash to change it. Submitted and persisted repository URLs remain canonical
GitHub HTTPS URLs.

Supply `GH_TOKEN` only to the GitHub worker with contents, checks, commit statuses,
and Actions read access, plus pull requests read/write access. The configured
PR operation opens or reuses a PR before CI inspection. The target repository
must trigger checks on PR creation/updates or candidate branch pushes; the
application does not dispatch workflows or reruns.

```sh
docker compose up --build -d --wait
docker compose run --rm client \
  --workflow software-change \
  --repository https://github.com/OWNER/REPOSITORY.git \
  --base-branch main \
  --issue-url https://trollee.example/issues/123 --wait \
  'Implement the requested change'
```

Use `--a2a` for A2A submission. `--branch` optionally sets the working branch;
otherwise it is `factory/<job_id>`. The optional issue URL is explicit prompt
context. An agent accesses it only through tools supplied by its deployment.

Factory API: <http://localhost:8000>; Temporal UI: <http://localhost:8233>.

All services use `TEMPORAL_ADDRESS` and `TEMPORAL_NAMESPACE`. The application
defaults to namespace `briquettes`; provision it on your Temporal server
before starting services. The Compose stacks explicitly select the development
server's existing `default` namespace. Keep all clients, including replay tools,
on the same namespace.

## Run the isolated mock demonstration

This stack calls no model or GitHub endpoint. A local bare repository receives
real commits and pushes. A deterministic `gh` fixture simulates pending, failed,
and passing CI; the first push is deliberately rejected once. The integration
test restarts the coder, checks its preserved workspace, validates the final
candidate, submits triage through A2A, and replays configured workflow histories.
Docker Compose 2.24.4 or newer is needed for the override file's `!override` tags.

```sh
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  up --build -d --wait
FACTORY_INTEGRATION=1 go test ./tests/integration -v -timeout 5m
# Stop this test stack while retaining its data:
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  down
```

Mock ports are 18000 (API), 17233 (Temporal), and 18233 (UI). Ordinary `go test
./...` skips this integration test. The nested `tests/fixtures/slug-project` module deliberately starts
with an unimplemented function; acceptance tests run on the generated candidate.

## Submit over HTTP or A2A

```sh
curl -fsS http://localhost:8000/jobs -H 'Content-Type: application/json' -d '{
  "job_id": "change-1",
  "workflow": "software-change",
  "inputs": {
    "task": "Implement the requested change",
    "repository": "https://github.com/OWNER/REPOSITORY.git",
    "base_branch": "main",
    "issue_url": "https://trollee.example/issues/123"
  }
}'
curl -fsS http://localhost:8000/jobs/change-1
curl -fsS -X POST http://localhost:8000/jobs/change-1/cancel
```

Submission returns 202 after Temporal accepts it. Status exposes
`execution_progress` while running and `execution_result` after completion.
A completed workflow can end in `changes_requested`; exhausted operational retries
fail the execution. Each history entry contains its typed exported results.
Artifacts download through `/jobs/<job_id>/artifacts/<artifact_id>`.

Reusing a job ID addresses the first accepted execution, even if the new body
differs. Temporal's history retention bounds this deduplication window.

The A2A agent card is at `/.well-known/agent-card.json`. A2A 0.3 supports
`message/send`, `tasks/get`, and `tasks/cancel`, asynchronously. Supply
`metadata.factory.workflow` and `metadata.factory.inputs` in `message/send`;
message text supplies `task` only when that input is declared and not explicit.
Reusing a `messageId` produces the same job ID. Result metadata contains the same
factory status as HTTP.

## Configuration and responsibility boundaries

The API and workers load workflow YAML from `WORKFLOW_DIR` (default:
`config/workflows`). Workflows declare their workers' queues, revisions, and
workspace owners alongside the steps. Supported operations are inferred from those
steps. Repeated worker declarations across workflows must agree on routing,
revision, and ownership; conflicting declarations, shared queues, unknown
operations, and undeclared workers prevent startup.

Each worker deployment selects its declaration using `WORKER_ID`. The API freezes
the selected workflow, inputs, and derived worker metadata in Temporal for each
accepted job. Changes affect later submissions; restart API and workers after
changing the catalog. Keep compatible workers for active execution revisions.
The image bundles the default catalog; a deployment can supply an alternative
`WORKFLOW_DIR` without changing application code.

Workflows define operations and coordination. Deployments supply private model
configuration, credentials, tools, and storage; workflow YAML contains no permission
allowlists. The GitHub worker runs PR and CI operations directly without an agent
harness. Agent workers run the typed implementation, review, and report modes,
whose schemas and result validation remain application contracts.
`AGENT_NATIVE_CONFIG_DIR` supplies selected native settings; `AGENT_PASS_ENV`
explicitly permits extra variables in agent processes. Settings are copied into a
fresh session home for every invocation; conversation histories are never copied.

Agent steps can load an ordered list of project instruction files under `with`.
For example, implementation can use:

```yaml
instruction_files:
  value: [IMPLEMENT.md]
```

Review can instead list `[REVIEW.md]`. Paths are relative to the `.workflow/`
directory in the executing worker's checkout: `IMPLEMENT.md` loads
`.workflow/IMPLEMENT.md`, and `REVIEW.md` loads `.workflow/REVIEW.md`. Arbitrary
filenames and subdirectories inside `.workflow/` are supported. Review reads from
the exact candidate checkout. Files appear in list order after the fixed execution protocol.
Inline `instructions` are optional and can add step-specific guidance after the
project files. Omitting both leaves the execution protocol and task context. Configured files
must exist, remain inside `.workflow/` (including symlink targets), and contain
UTF-8 text with at most 64 KiB of combined contents. A file error prevents agent
invocation. Each fresh attempt rereads the retained files; recovering an accepted
implementation answer or a completion receipt does not invoke the agent again.
The bundled `software-change` workflow declares `IMPLEMENT.md` for implementation
and `REVIEW.md` for review, so its target repository must contain
`.workflow/IMPLEMENT.md` and `.workflow/REVIEW.md`. Custom workflows can omit
`instruction_files` when project files are not needed. The bundled flow supplies
no default inline instructions.

A workspace is identified by `(job_id, owner_id)` under `WORKSPACE_ROOT`.
The workspace manager creates its directory automatically on first acquisition.
`git.checkout` separately initializes the coding branch or checks out an exact
published candidate for review. Code-consuming agent steps bind `checkout` to
that step's `workspace` output on the same worker. Workflow validation requires
checkout to precede the agent on every path; agents verify local checkout state
and never fetch or repair it themselves.
Attempts and revision visits reuse its files with a new agent session. A filesystem
lock serializes writers; deployment owns storage fencing across nodes and must
terminate the complete container/process tree when replacing a crashed worker.
Coder and reviewer have separate volumes. Reviewer candidates live under `candidate/`;
its persistent `notes/` directory survives candidate replacement. Candidates cross worker boundaries as canonical repository, branch, baseline and
commit references. A receiving worker fetches the exact published SHA through the
same configured Git transport used by checkout and push; it never substitutes a
moving branch tip or implicitly publishes an unpublished candidate. Workflow YAML
must put `git.push` before a remote candidate consumer. Logs, reports
and completion receipts use `ARTIFACT_DIR`; producer-local checkout paths do not
travel in workflow messages. Temporal persists references and outputs, while
the artifact store and workspace volumes persist files. Back up all three.

The implementation agent proposes a structured summary and commit message.
Worker code records that accepted answer, commits the owned workspace, and verifies
that HEAD is the returned candidate and the working tree has no tracked or
nonignored untracked changes before reporting success. Ignored build products may
remain. Push is a separate activity consuming that exact SHA. No full-worktree
archive or Git bundle is created. A standalone `git.commit` operation remains
available for other workspace-modifying activities.

Accepted answers and prepared commit intents live beside the job/owner workspace
on its PVC. After an agent interruption, a fresh session sees partial edits. After
an answer is accepted, retries skip the agent and recover the prepared commit. Its
SHA is recorded and pinned in the existing Git object database before the branch
moves; a retry recognizes the same commit after a lost reply. Unexpected edits or
branch movement fail without overwriting work. `github.pr.create` reconciles an
existing matching open PR before creating one and exports its URL. A retry after
a lost response reuses the created PR. Closed, ambiguous, or mismatched PRs fail
explicitly. Its placement is controlled by workflow YAML.

| Entry point / package | Responsibility |
| --- | --- |
| `cmd/api`, `internal/api` | HTTP/A2A translation, catalog resolution, submission/status/cancel |
| `cmd/orchestrator`, `internal/orchestrator` | Serial routes, visit limits, retries and polling timers |
| `cmd/worker` | Compose only advertised typed activities and private worker dependencies |
| `internal/definition`, `internal/operations` | Strict YAML, graph/binding validation, typed dispatch metadata |
| `internal/agent`, `internal/harness` | Persona prompts and result validation; native CLI/session/process lifetime |
| `internal/gitops`, `internal/githubci` | Mechanical Git operations and short `gh` inspections |
| `internal/workspace`, `internal/artifact` | Workspace ownership; immutable objects and durable receipts |

The orchestrator has no repository mount, model key, GitHub token or harness.
A GitHub-only worker needs no model configuration. The original fixed demo
pipeline and its compatibility services have been removed.
`tests/fixtures/slug-project` is used only by the mock integration stack.

Detailed contracts: [design](docs/superpowers/specs/2026-10-17-configurable-factory-design.md)
and [workflow contract](docs/superpowers/specs/2026-10-17-workflow-contract.md).
The CLI's [`gh run view`](https://cli.github.com/manual/gh_run_view) and
[paginated API](https://cli.github.com/manual/gh_api) supply exact CI run data.

## Verify

```sh
go test ./...
go test -race ./internal/...
go vet ./...
docker compose config --quiet
```

The shared worker image includes Git, `gh`, Go, Node.js/npm, curl, and the Codex
and Claude CLIs. Deployment manifests can select an extended image when a worker
needs additional runtimes. Mount configuration read-only and supply a writable
workspace PVC and artifact location. Workers create their directories themselves;
no init container is required. Native CLIs run noninteractively with fresh session
homes. Relative and dangling source symlinks are supported when their resolved
targets remain inside the source tree; escaping links are rejected.

GitHub Actions runs the [CI workflow](.github/workflows/ci.yml) on pull request
creation/updates/reopening and pushes to `main`, using the same self-hosted runner
scale set as Trollee. Go tests, race checks and vet run on the briquettes. The
[integration script](scripts/ci-integration.sh) builds the application and runs
mock recovery/replay beside the Docker daemon, so remote Docker needs no checkout
bind mounts or host port forwarding. Each run owns separate images, volumes and
network resources; cleanup never prunes the shared daemon.

After tests pass, same-repository PRs publish the shared runtime image with
`dev-pr-<number>-<short-sha>` and `sha-<short-sha>` tags. Main publishes
`0.<run-number>.0`, `latest`, and `sha-<short-sha>`, matching homelab-images' tag
pattern. Fork PRs run tests and image-build validation without publishing.
The registry/image path and briquettes label are defined in the workflow.
Registry access follows Trollee's existing no-login setup; tests need no model,
GitHub, or registry credentials. Verbose build/integration output is printed only
on failure. Reproduce the integration job locally with
`TEST_NAMESPACE=local-check scripts/ci-integration.sh`.
