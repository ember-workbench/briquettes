# Fresh workspaces for step visits

## Agreed behavior

Every new visit to a workspace-owning workflow step gets a new directory. Retries
of that same visit reuse its directory and recovery records. A step's repository
state comes from its declared Git inputs, without inheriting a worker's current
checkout or files from an earlier visit.

For implementation and review, the application executes four private activities:

1. Prepare the visit's workspace and check out its declared Git source.
2. Run the agent.
3. Commit its accepted changes.
4. Push the exact resulting commit.

Each activity retries independently. Successful preparation is not repeated by an
agent retry; commit and push retries do not repeat the agent. These activities
complete one logical configured step visit and receive the same explicit visit
workspace reference. They do not create a sequence of public workflow steps.

The workflow author chooses the next configured step and its inputs. Completion
does not modify another step's workspace or introduce routing and CI policy.

## Workspace identity and storage

Extend `WorkspaceID` to include job ID, owner ID, configured step ID, and visit
number. Exclude the Temporal attempt number, pod identity, activity phase name,
and private commit/push invocation IDs.

Derive a stable 16-character hexadecimal identifier from SHA-256 over a canonical
encoding of the full workspace identity. Store visits under:

`WORKSPACE_ROOT/jobs/<job>/<owner>/visits/<hash>/workspace`

The visit directory contains the identity record, lease lock, initialization
records, accepted answers, commit intents, invocation logs, and optional notes.
The source repository has one fixed location: `workspace/`. Remove the owner-wide
active-candidate marker and automatic selection between multiple checkout paths.

Keep the full identity in `identity.json` and compare it when acquiring a lease.
A hash collision or identity mismatch fails without reusing the directory.
Missing established workspace files also fail instead of silently reconstructing
lost partial work. New steps and new visits cannot see earlier visits' files.
Any later transfer of notes or generated files must use an explicit input or
artifact. Workspace cleanup and retention policy are outside this change.

Define hash lengths and directory conventions as constants in the workspace
package. Other packages acquire and use the workspace reference without
constructing storage paths themselves.

## Public Git inputs

The request root contains job ID, workflow name, and `inputs`. The software-change
workflow declares `repository`, `base_branch`, and `working_branch` as required
inputs and binds them through `inputs.*`. The repository workflow loader reads
repository and base branch from inputs to locate the YAML before resolving it.
Working branch requirements belong to the selected workflow. This request-shape
change was approved during execution; no compatibility layer is required.

An implementation step declares repository, base branch, and working branch. It
may additionally bind an exact candidate as its starting source. Without a
candidate, preparation resolves the base branch and creates the working branch
from that pinned baseline. With a candidate, preparation fetches its exact commit
and baseline, attaches the supplied working branch, and records the expected
published branch tip. Conflicting repository or branch inputs fail.

A review step requires an exact candidate. Any supplied CI report must still pass
for that input SHA. Review may edit files and propose a commit message.

Preparation pins its resolved source before publishing initialized workspace
state. Retries use that source and reject changed invocation inputs; they do not
follow a moving branch tip. Branch checkouts remain shallow, and candidate
ancestry retrieval remains bounded.

The public `checkout` workspace binding and configured `git.checkout` operation
are removed. A checkout activity remains registered privately on agent workers
as preparation for implementation and review visits. Workflow validation checks
the declared Git inputs instead of requiring a preceding same-worker checkout.

## Private handoffs and recovery

The orchestrator assigns the workspace identity from the configured step visit
and worker owner. Preparation, agent execution, commit, and push receive that
identity explicitly. Phase invocation/receipt identities remain distinct from
the producing step and from each other.

Preparation returns the pinned source used to construct the concrete agent
activity input. The agent verifies the prepared repository under the supplied
lease. It does not search for an active checkout or infer a previous visit.

Accepted answers and Git intents remain durable within the visit. Preserve the
existing protections against duplicate commits, changed inputs, unexpected
edits, branch movement, and lost activity replies. A no-change completion reuses
HEAD. Push still reconciles the expected remote commit without force-pushing.

Commit and push consume the producing visit's explicit workspace reference.
Worker ownership and full workspace identity are validated before access; a
reference cannot grant access to another worker's private storage.

After publication, the configured step exports the summary, proposed commit
message, working branch, and published candidate. Review also exports its
decision and feedback. Local filesystem paths are not public outputs.

Report-only steps get an empty visit workspace and retain their existing report
contract. They have no automatic Git preparation, commit, or push sequence. The
removed platform-triage template is not restored.

## Workflow bindings

Keep the software-change template's existing business routes. Remove the
standalone checkout stages and the previously added revision-checkout and final-CI
stages. Preparation is internal to each code-producing visit.

The implementation step explicitly binds its optional candidate from
`incoming.candidate`: the first visit has no candidate, a failed CI gate returns
the inspected candidate, and a review rejection returns the reviewer's published
candidate. The CI operation therefore exports its input candidate alongside its
checks and feedback. This is an identity handoff, not a routing decision.

The PR and CI steps bind the published implementation candidate; review binds
the candidate inspected by CI. Author-controlled routes determine whether any
published review changes proceed to another check, implementation, or an end
outcome. The engine adds none of those routes.

## Verification

Tests must establish:

- The same visit reuses its directory, partial files, and exclusive lease.
- Different steps, visits, owners, and jobs have different workspace identities.
- Full-identity mismatch and missing established files fail safely.
- A new coder visit starts from its explicitly supplied SHA in a different
  directory, without previous untracked files, dependencies, or notes.
- Moving a remote branch does not replace an explicitly supplied source SHA.
- Checkout, agent, commit, and push failures retry only their own phase.
- Commit and push receive the exact workspace reference for the producing visit.
- Reviewer edits reach another step only through the candidate bound by YAML.
- Workflow validation accepts explicit Git inputs and rejects public checkout,
  commit, push, and removed patch-export operations.
- Report visits remain fresh without invoking Git completion activities.

Update the mock integration probe to discover visit workspaces through the new
identity rather than assuming one fixed coder directory. Run the full Go suite,
race checks, vet, and Compose validation. Run the isolated Docker integration
stack if available; otherwise report it as unexecuted.

## Scope

Keep the existing workflow wire name. Add no migration or compatibility layer.
Preserve the software-change workflow’s required branch inputs, editable reviewer contract,
automatic independently retryable publication, shallow Git access, and removal
of patch export and the bundled triage workflow. This change addresses workspace
lifetime and explicit handoffs; it does not redesign the general workflow engine
or add a future triage request contract.

The user reviewed the design, authorized implementation, and subsequently
explicitly approved including this spec and the implementation plans in the PR.
