# Configurable steps and operation ownership

## Purpose and scope

Make the current PR readable by giving each decision one clear owner. A maintainer
should be able to start at a configured step, find its supported inputs and
outputs, follow its execution, and locate its recovery records without learning
the internals of unrelated packages.

The user identified scattered responsibilities and confusing Git repository
concepts, then supported an ownership split with configurable steps at the
center. This design applies that direction to the current PR. Preserve its
intended behavior: fresh workspaces for new visits, retained partial work on
retries, editable reviews, and independently retried Git publication.

Use the existing packages. Keep public wire values, workflow YAML, activity
names, scheduling order, activity IDs, phase identities, workspace addresses,
and durable record formats unchanged except for the explicitly simplified CI
contract described below. New or changed design documents and
implementation plans remain uncommitted for user review, as required by AGENTS.md.

## Steps operations and activities

A configured **step** is a node in a repository-owned workflow. Its ID, operation,
worker, bindings, routes, polling, and execution limits come from YAML. Step names
such as `implement` and `review` are template choices; the engine must not branch
on those names. Multiple steps may select the same operation with different
instructions, inputs, workers, and routes.

An **operation** is an application-defined capability with fixed input fields,
output fields, outcomes, and execution semantics. Workflow authors connect the
supported operations; they do not define new executable capabilities through
YAML. The existing public operations remain `agent.run`, `github.pr.create`, and
`github.ci.inspect`.

An **activity** is an independently scheduled and retried execution effect.
Completing one operation can require several activities. Implementation and
review are modes of `agent.run`, selected by `result_contract`; each executes
checkout, agent, commit, and push in that order. Report mode executes the report
activity without Git preparation or publication.

| Current template step | Selected operation | Execution |
| --- | --- | --- |
| `implement` | `agent.run`, implementation contract | Checkout, agent, commit, push |
| `pull-request` | `github.pr.create` | Create or reconcile a PR |
| `checks` | `github.ci.inspect` | Inspect the candidate, with configured polling |
| `review` | `agent.run`, review contract | Checkout, agent, commit, push |

The graph routes only after the selected operation is complete. Commit or push
failure cannot publish a successful implementation or review result to the next
configured step. Workflow authors retain control of business routes, including
whether reviewer changes receive another CI inspection.

## Package ownership and dependency direction

| Module | Responsibility | Implementation details hidden from callers |
| --- | --- | --- |
| `contracts` | Shared serializable values, stable protocol vocabulary, and pure validation of those values | No operation registry, graph validation, filesystem access, or execution effects |
| `definition` | YAML parsing, worker configuration, graph and binding validation, input resolution, frozen executions | Graph analysis and configuration diagnostics |
| `operations` | Supported operation declarations, binding resolution, typed activity payload construction, and result validation | Field maps, mode selection, and public versus activity result shapes |
| `orchestrator` | Execute the frozen graph, enforce visit limits, schedule selected operation activities, and poll | Temporal options, timers, and the fixed code-visit sequence |
| `workspace` | Address and lock one visit workspace; verify its stored identity | Directory hashing, identity files, and lease management |
| `gitops` | Prepare and verify a checkout, commit accepted edits, publish exact commits, and reconcile Git recovery | Git commands, staging directories, initialization records, commit intents, publication state |
| `agent` | Load prompt context, invoke a harness, validate and durably accept agent answers | Session homes, invocation logs, accepted answers, and prompt assembly |
| `repositoryworkflow` | Retrieve the requested workflow file and record its source commit | Temporary bare Git storage and blob retrieval |
| `githubpr`, `githubci` | Perform their respective GitHub operations | External response parsing and reconciliation |
| `cmd/worker` | Construct dependencies, guard worker identity, register supported activities | Private deployment configuration and wiring |

`operations` depends on `contracts`, with no dependency on Temporal or activity
implementations. `definition` uses operation declarations to validate configured
steps. `orchestrator` depends on `contracts`, `operations`, and Temporal; it must
not import `gitops`, `agent`, or GitHub activity implementations.

Move the operation declarations and field-shape validation currently in
`contracts/operations.go` into `operations`. Put step configuration policy,
including advertised worker capability, required workspace ownership, and route
completeness, in `definition`. Shared field names and protocol constants retain
one definition in their owning package; moving behavior must not duplicate them.

Pure checks shared across layers, such as commit-message validation, belong with
the corresponding shared Git values in `contracts`. They return ordinary
validation errors. Activity entry points map invalid input to the existing
Temporal error categories. Do not import an activity implementation to reuse a
pure check.

## Operation execution and result interfaces

Keep operation selection in `operations` and Temporal scheduling in
`orchestrator`. Make the supported execution forms explicit: one activity, or the
fixed code-visit sequence. Use ordinary concrete descriptors and functions.
Do not add a plugin registry, arbitrary activity graph, or generic execution
framework. CI has one implementation and one activity name, as described below.

Distinguish a complete operation result from an individual activity result in
the operation declaration. An implementation activity returns its accepted
summary and proposed commit message. A review activity additionally returns its
decision and feedback. Their complete operation results also include the
published candidate and working branch.

Replace the current decoder behavior that deletes candidate and branch fields
from a public output map. Both result shapes must be declared deliberately and
validated through the same field-shape rules. Assemble and validate the complete
operation result after successful publication, before routing or exporting it.

The code-visit sequence remains in one clearly named execution path within
`orchestrator`. It assigns one workspace to the configured visit, prepares the
source, supplies that exact source to the typed agent input, commits the accepted
edits, and pushes that exact commit. Phase results must match the expected
workspace and repository identity. Keep mode-specific input handling together
so callers do not repeat implementation/review type switches throughout the
sequence.

## One CI contract

The user explicitly requested removing the multiple CI versions and naming the
remaining exact-commit activity V1. `github.ci.inspect` always schedules
`InspectGitHubCIV1`. Its sole `CIInput` contains invocation identity and the
candidate. The sole entry point is `githubci.Activities.Inspect`.

Keep the current exact-commit checks/statuses behavior, including pending when
no results are reported, rerun reconciliation, diagnostics, and bounded result
size. Remove workflow/event/required-job selection, its implementation and
fixtures, alternate activity registration, V2 naming, and compatibility dispatch.
The CI report contains the exact candidate SHA, outcome, feedback, displayed
checks/statuses, and optional diagnostic artifact. Remove old workflow/run/job
report fields. Retain Actions run metadata needed to retrieve diagnostics for
failed checks; that is part of the single implementation.

This is an intentional CI contract change. No aliases, migrations, old payload
support, or compatibility with recorded old CI executions are required. Reject
removed selection fields in configured steps as unknown inputs.

## Git repository lifetimes and recovery

Use these names consistently in code comments and current architecture docs:

| Concept | Owner and lifetime |
| --- | --- |
| Repository URL | A shared remote identity carried in requests and candidates |
| Workflow source | Repository, branch, commit, and path identifying the frozen workflow configuration |
| Workflow fetch | Temporary bare storage owned and removed by `repositoryworkflow.Load` |
| Visit checkout | The persistent working directory protected by the visit lease |
| Preparation staging directory | Temporary Git storage used to establish that visit checkout |
| Prepared source | The pinned candidate from which that visit starts |
| Committed candidate | The exact commit produced after the accepted agent answer |
| Expected published tip | The remote commit that publication may safely advance |

Workflow fetching and visit checkouts have different purposes and credentials.
Keep their implementations in their owning packages. A temporary staging
directory is an initialization detail of a visit checkout.

Within `gitops`, separate the Temporal activity entry points from the concrete
Git implementation. The entry points validate invocation ownership, acquire and
release leases, handle activity receipts, and translate errors. The concrete
implementation owns Git commands and Git recovery records. Wire that same
implementation into the agent's narrow checkout-verification interface, rather
than using the Git activities receiver as an ordinary agent dependency.

Bring record types, paths, loading, and consistency checks together in one
Git-state implementation. Checkout initialization, prepared-source verification,
commit, and push must use it instead of each interpreting metadata independently.
Keep the existing initialization record, prepared-source record, repository
state, and commit intents and preserve their serialized formats. Their recovery
roles differ even where they repeat identity fields. Avoid new overlapping
repository wrappers, compatibility aliases, or a parallel storage layer.

Retain the narrow verification interface consumed by agents. It verifies the
prepared source while allowing partial edits; it cannot fetch, replace, commit,
or publish the checkout. Committed-candidate verification remains internal to
the Git implementation.

## Utilities with demonstrated callers

The user requested auditing utility packages, specifically `filetree`, and
keeping helpers only where their behavior and sharing are needed. Package
placement follows actual consumers. Use a public `pkg` package only for a real
external consumption requirement; shared application helpers can remain internal.

`filetree.Copy` has one production caller, checkout preparation, and
`ValidateLink` is only used by that copy. Move both into `gitops` as private
checkout-copy helpers and remove `internal/filetree`. Preserve relative and
dangling links contained in the source tree, reject escaping links and cycles,
and replace partial destination entries without following destination links.
Retain the copy implementation because `os.CopyFS` refuses existing files and
follows destination symlinks, which conflicts with partial-copy recovery. Name
the link-traversal budget in the owning package.

`process.Run` has independent production consumers in `gitops`,
`repositoryworkflow`, and `harness`. Keep this small internal utility: it owns
subprocess-group cancellation so a caller cannot release a workspace lease
while a descendant keeps writing. Domain-specific configuration, receipts, Git
state, and session setup remain with their existing owners. Do not collect
unrelated helpers into a general `util` package or extract a package based on
hypothetical future reuse.

## Validation and errors

Centralize identical repository URL parsing, branch checks, commit-format
checks, and commit-message checks alongside their shared protocol values.
GitHub owner/repository extraction should reuse canonical URL parsing. Preserve
intentional differences such as Git object ID support versus GitHub SHA
requirements.

Apart from the explicit CI contract change, this refactor must not silently
widen or tighten accepted inputs. If existing
validators disagree, preserve their acceptance behavior through explicit policy
until a separate behavior correction is approved. Shared parsing must not hide
those differences behind inconsistent copies of the same validation code.

Keep cancellation, retryable infrastructure failures, and nonretryable invalid
input distinguishable. Preserve current Temporal error types and receipt
identity. Git recovery must continue rejecting changed inputs, unexpected edits,
lost established workspaces, and unexpected remote movement.

## An implementation visit through the modules

1. `definition` parses the YAML node and checks its operation, worker, inputs,
   bindings, routes, and limits before freezing the execution.
2. `orchestrator` enters the node and assigns its configured step ID and visit.
3. `operations` resolves bindings and constructs the selected operation input.
4. `orchestrator` schedules checkout, agent, commit, and push with independent
   retries and the same visit workspace identity.
5. `gitops` prepares the checkout. `agent` verifies it through its narrow
   dependency, invokes the harness, and accepts the structured answer.
6. `gitops` recovers or creates the commit and reconciles its publication.
7. `operations` validates the complete result. `orchestrator` records that result
   and follows the route chosen by its outcome.

## Verification and documentation

Use the existing externally observable contracts as the verification surface.
Preserve tests for exact-source checkout, partial-work retention, fresh visits,
phase retries, accepted-answer recovery, commit recovery, remote reconciliation,
reviewer handoffs, report mode, cancellation, and the sole V1 exact-commit CI
contract.
Update tests coupled to relocated internals instead of retaining obsolete
forwarding helpers. Add focused regression coverage only where a changed seam
leaves one of these behaviors unverified. External contract expectations use
literal values, independently of production constants.

Verify that differently named configured steps can reuse operations without
step-name checks, code steps export only after successful push, and report steps
skip Git completion. Confirm the dependency direction by inspecting package
imports. Run the full Go suite, relevant race checks, vet, and Compose
configuration validation. Run the existing isolated integration probe when the
environment supports it and report any unexecuted checks.

Update README.md and docs/how-it-works.md to explain steps, operations,
activities, package ownership, and Git lifetimes using this vocabulary. Keep
historical design records intact. Current architecture documentation must link
to the resulting implementation locations.

The cleanup is complete when those execution paths are easy to follow, shared
policy has one owner, the orchestrator has no activity implementation imports,
and the preserved behavior checks pass.
