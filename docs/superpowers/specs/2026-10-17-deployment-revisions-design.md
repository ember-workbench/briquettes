# Deployment configuration, PR creation, and commit CI

## Intent and scope

Continue the existing configurable serial factory. Deployment configuration belongs
in the adjacent homelab repository; activity behavior belongs in briquettes.
The demo repository supplies the small CI example. This supplements the existing
factory design and supersedes its deferred PR creation and workflow-specific CI
sections. It does not redesign routing or agent result contracts.

The agreed development graph is:

```text
prepare -> coding (including commit) -> push -> PR -> CI -> review -> approved
                 ^                                  |       |
                 +--------------- failed -----------+       |
                 +--------------- changes_requested --------+
```

Each revision pushes its new committed candidate, reconciles the same PR, and
inspects that candidate's checks. Workflow authors can insert existing operations
before PR creation. Ordering belongs exclusively to workflow YAML.

## Preserved constraints

- Execute graph steps serially; retain routing, activity retries, polling, and
  bounded loops. Retain implementation, review, and report result contracts.
- Kubernetes and Temporal namespaces remain `briquettes`.
- Use the existing Temporal server, agent gateway, and Git proxy.
- Preserve separate permissions, credentials, tools, and persistent workspaces per
  persona, with one PVC per persona using `synology-iscsi-ephemeral`.
- Use a fresh noninteractive agent session per invocation and Codex YOLO mode.
- Coding succeeds only after its activity commits and verifies a clean worktree.
  Pushing remains a separate activity.
- Exchange candidates through GitHub push/fetch, without archives, Git bundles,
  or a shared workspace PVC.
- Add no network policies. Claude and arbitrary agent decision outcomes remain
  deferred. Worker restart/recovery testing remains deferred.
- No cluster access, secret-value retrieval, merge, deployment, or live smoke run
  is authorized by these revisions.

## Homelab configuration

Add deployment-owned workflow, worker, persona descriptor, and persona instruction
files beneath `apps/base/briquettes/`. Generate ConfigMaps from those files.
Replace image-copy catalog/descriptor init containers with read-only mounts.
Keep the workspace directory initialization that prepares each private PVC.

The API receives the full configured public catalog. Each persona worker mounts
its own descriptor and persona instructions; the GitHub worker mounts its own
descriptor. Preserve native Codex configuration and credential boundaries.
Workflow, worker, and persona directories remain ordinary filesystem inputs to
the application, with no Kubernetes dependency in Go code.

Workflow selection uses the declared `name`, independent of filename. The API
already supports this and reads its catalog at startup. Generated ConfigMap name
hashes must update pod references so configuration changes roll consumers.
No hot reload is added. Accepted executions retain their frozen configuration.

The application retains local examples and fixtures; these are not the source of
deployment configuration. Homelab documentation links to authoritative files.
Do not change the deployment image tag until an appropriate new build exists;
do not deploy as part of this task.

## Explicit PR operation

Add `github.pr.create` as a typed non-agent operation, registered by the existing
GitHub worker. Inputs are `candidate`, `base_branch`, `title`, and `body`. Output
is `url`, with outcome `completed`. Return the URL through ordinary step exports
and execution history. No special orchestration behavior or result-contract
changes are required.

Accept only a canonical supported GitHub repository and a valid exact candidate
SHA and branch. Confirm the remote head branch points at the candidate. Search
PRs by repository, head repository/branch, and base branch. Reuse one matching
open PR only after confirming its current head SHA. Existing metadata need not
be rewritten. Reject ambiguity, head mismatch, or a matching closed/merged PR
rather than opening an unintended replacement.

When no matching PR exists, create it with explicit title/body/base/head, then
verify the returned identity. If creation returns an uncertain error, re-query
before reporting failure. Every activity retry begins with reconciliation. A
lost response therefore recovers the created PR rather than creating another.
Permission failures remain operational errors and never route to coding.

The workflow binds title from the task and body from the implementation summary;
the same operation can accept other literal or declared bindings. Configure its
visit bound consistently with the existing revision loop. Only the GitHub worker
receives PR-management credentials; update permission documentation without
retrieving or modifying any token.

## Simple CI policy

The user selected a simple pass/fail gate after GitHub required-check discovery
proved unavailable for the demo repository's current GitHub plan. Do not add a
repository policy file, branch-protection discovery, or repository settings changes.

`github.ci.inspect` consumes only `candidate`. Remove `workflow`, `event`, and
`required_jobs` from the public workflow inputs. Query paginated check runs and
commit statuses against the literal candidate SHA, never a moving branch or
unrelated green commit. Inspect active check suites as well so a discovered
unfinished suite cannot be hidden by an already completed job.

Evaluate the latest check-run execution for each check identity (including its
GitHub App) and the latest commit status per context. Preserve separate identities
for distinct producers. Fetch all pages; validate returned commit identities.

- `pending`: no checks/statuses have appeared, or an observed check, suite, or
  status is unfinished and no observed terminal failure exists.
- `failed`: an observed terminal check does not conclude `success`, or a commit
  status is `failure`/`error`. Skipped, neutral, cancelled, timed-out, and
  action-required checks cannot turn into a pass. Include their actual conclusion.
- `passed`: at least one check/status is present, all observed latest checks and
  statuses succeed, and no discovered suite remains unfinished or failed.

Authentication, malformed data, and permission failures are activity errors;
transport and rate-limit errors use bounded retries. Unknown states fail clearly
rather than pass. Existing bounded workflow polling handles pending and timeout.

Reports identify the candidate SHA and individual checks/statuses with names,
conclusions, and URLs. Failed results provide actionable feedback using available
check output/annotations and bounded GitHub Actions failed-job log excerpts.
Failure is still reportable if optional diagnostics cannot be fetched. Bound the
combined feedback and report so they fit the existing 64 KiB result limit.
The failure route sends this feedback to coding; agents cannot override CI.

This gate evaluates reported results, not completeness against an expected check
set. It cannot detect a check that GitHub has not reported, or predict checks
created after the inspection completes. No checks is always pending. This is the
explicit temporary limitation of the simpler policy.

## Demo CI

Keep the current CI job and briquettes. Trigger on PR `opened`, `synchronize`, and
`reopened`, plus pushes to `main`. Remove other branch-push triggers. Check out
`github.event.pull_request.head.sha || github.sha` so PR jobs execute the exact
candidate instead of the synthetic merge checkout. No manual dispatch, new PR,
or smoke job is launched by this work.

## Compatibility and verification

Keep historical operation names stable. Implement the revised CI activity under
a new versioned activity name rather than reusing the old wire contract for a
different input shape. Add the PR activity through the existing contract,
binding, result-decoding, worker-registration, and capability-validation paths.
Do not introduce a generic plugin framework or alter the serial interpreter.

Verify PR reuse, lost creation responses, duplicate-create races, closed PRs,
wrong head/base/repository, candidate movement, and permission errors using fakes.
Verify exact-SHA matching, pagination, latest reruns/statuses, duplicate check
names across apps, empty results, pending suites, failed and non-success terminal
conclusions, unavailable logs, feedback limits, and failed-CI revision routing.
Exercise the serial push/PR/CI/review graph and configured PR placement in the
Temporal test environment. Retain clean-commit and fresh-session coverage.

Locally render homelab Kustomize resources and validate generated ConfigMap
references, declared-name selection, read-only mounts, removed copy init
containers, namespace, private PVCs, and preserved credential mounts. Run Go
tests, race checks, vet, and formatting checks appropriate to the application
changes. Update mock integration fixtures affected by the new GitHub operations.
No cluster command is part of local verification.

Homelab work starts on a conventional branch from refreshed `main`, following
its AGENTS.md. Continue the application's existing PR branch; use a conventional
branch for demo changes. Use Conventional Commits and leave all changes unmerged.
