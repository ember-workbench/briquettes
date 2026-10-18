# Workflow-owned agents

The workflow is the source of truth for agent execution mode, project instruction
files, optional inline guidance, task inputs, and routing. Remove persona
descriptors, persona Markdown, per-persona result-contract allowlists, and persona
fields from execution configuration and snapshots. The user approved this design
in conversation; old-job compatibility is outside scope.

`agent.run` retains its literal `result_contract` selector: implementation commits
through worker code, review consumes an exact candidate and returns a decision,
and report publishes an artifact. Every worker advertising `agent.run` registers
all three typed activities. Mode, schema, checkout, result, and SDK worker identity
checks remain enforced. A small fixed execution protocol in the application
retains worker-owned Git/publication responsibilities and review immutability;
project coding conventions and review criteria belong in declared project files.

Workflows declare workers by ID with queue, revision, and workspace owner. The
catalog infers operations from steps. Shared worker declarations must agree;
undeclared workers, unknown operations, queue collisions, and invalid owners fail
startup. Workers select `WORKER_ID` from the same `WORKFLOW_DIR` catalog as the API.
Remove the workers directory and external worker descriptor configuration too.
Each execution freezes its own workflow's derived workers, while worker startup
unions its operations across all catalog workflows. Permissions, tools, native
settings, and credentials remain deployment configuration and are never authored
or inferred as workflow permission rules.

Workspace identity becomes `(job_id, owner_id)` and retains the job/owner directory
layout and exclusive leases. Checkout and agent activities must use the same
configured owner; no workflow-supplied filesystem paths are introduced. The
`.workflow/` root, required declared files, optional inline instructions, accepted
answer recovery, and separate checkout retries retain their semantics.

Homelab uses the image's bundled workflows instead of
maintaining identical catalog copies. Remove catalog ConfigMaps and mounts,
persona configuration, and obsolete environment variables. Keep deployment-owned
environment settings, native agent configuration, credentials, storage,
and endpoints. Image paths are explicit in remaining deployment environment
configuration. Local rendering is permitted; cluster and secret-store access is
not authorized.

Verification covers catalog loading without personas, all agent modes, worker
startup without persona settings, owner mismatch rejection, schema/response
validation, project prompt composition, preserved Git/checkout recovery, and
Docker recovery/replay. Push the application change to pull request, wait for its image
build, verify its registry manifest, update homelab pull request to that exact tag,
render it, and validate the bundled catalog with the new loader and rendered mounts. Update both PR
descriptions. Leave both PRs unmerged and do not access the cluster.
