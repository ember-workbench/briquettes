# Repository-owned workflows

Status: implemented and verified on `feat/repository-workflows`.

## Intent and scope

Repositories own their workflow definitions and agent instructions. Workers know
their handlers independently of any workflow. A submission identifies the
repository, base branch, and workflow name; the API loads that workflow from the
specified branch through the existing agent gateway Git transport.

Use named constants for shared domain/protocol values, filesystem conventions,
and operational limits, as documented in `AGENTS.md`.

Keep the serial interpreter, typed operations, validation, retries, workspace
ownership, and frozen execution model. This change does not introduce worker
discovery or workflow/worker version compatibility negotiation. Existing worker
revision fields and invocation guards can remain; workflows do not declare or
select worker revisions.

## Repository conventions

```text
.midnight/
  instructions/
    IMPLEMENT.md
    REVIEW.md
  workflows/
    software-change.yaml
```

The workflow name selects exactly `.midnight/workflows/<name>.yaml`. Use the
existing bounded identifier syntax for names; callers cannot supply paths.
The YAML's declared `name` must match the requested name. There is no search of
other branches, alternate extensions, or bundled workflow fallback.

`instruction_files: {value: [IMPLEMENT.md]}` resolves relative to
`.midnight/instructions/` in the executing worker's checkout. Preserve list order,
optional inline guidance, UTF-8 validation, the combined 64 KiB limit, and path
and symlink confinement. Review continues reading instructions from the exact
candidate checkout. This moves the root without changing instruction timing.
Replace the old `.workflow/` convention without a compatibility fallback.

## Submission contract and loading

Group the three workflow locators at the top level of the HTTP request (and in
the equivalent A2A factory metadata). Workflow-defined values remain in `inputs`:

```json
{
  "repository": "https://github.com/OWNER/REPOSITORY.git",
  "base_branch": "main",
  "workflow": "software-change",
  "inputs": {
    "task": "Implement the requested change"
  }
}
```

All three locator values are required. `base_branch` is the branch supplied in
the request, never an inferred repository default. Remove the server's default
workflow selection; CLI flags retain their names and require the locator values.

Input validation is generic: the selected workflow declares accepted names,
types, required values, and defaults. `task` remains a string input declared by
the example workflows; it is not a reserved API field. Step bindings explicitly
control its use, for example `task: {from: inputs.task}` supplies the agent
operation's task parameter. Do not automatically turn arbitrary inputs into agent
prompt content. Repository-file spec inputs and malicious-prompt handling are
outside this change's scope.

Expose the validated top-level locator values through `request.repository`,
`request.base_branch`, and `request.workflow` binding references, separately from
workflow-defined `inputs.*`. Update checkout bindings in the example workflows
to use the request references. These references are always available and have
string values; unknown request references fail binding validation.

Submission proceeds as follows:

1. Validate job identity and the locator values before Git access. Reuse the
   canonical GitHub HTTPS URL, branch-name, and workflow-name validators.
2. Fetch the specified branch in an isolated temporary Git directory and resolve
   the fetched commit. Read the single workflow file from that commit without
   creating a working checkout. Remove temporary files after success or failure.
3. Parse the YAML and validate its graph, operations, bindings, policies, and
   selected workers using the existing validation rules.
4. Validate `inputs` against the workflow declarations and apply defaults.
   Missing required inputs, invalid types, and undeclared inputs reject the
   submission. Do not inject locator fields into `inputs`. HTTP and A2A use the
   same explicit input map; remove the special A2A message-text fallback for
   `task`. The CLI continues placing its positional task text in `inputs.task`.
5. Freeze the resolved definition, normalized inputs, selected worker descriptors,
   and source metadata, then start Temporal as today.

Source metadata records repository, requested base branch, resolved commit, and
workflow path. Include it in the frozen execution digest. A running execution
never reloads the workflow, even if its branch or file changes. Keep existing
worker checkout behavior: the workflow source commit identifies the configuration
snapshot; this change does not pin every later checkout to that commit.

Use Git subprocesses with the same `insteadOf` rewrite already configured for
coder and reviewer. Add that configuration to the API service. The shared runtime
image already contains Git. Gateway authentication remains at the gateway; the
API receives no Git token or `GH_TOKEN`.

Fetching respects request cancellation and a bounded 30-second loading timeout.
Use argument-based subprocess calls, noninteractive Git, a shallow branch fetch,
and the existing 256 KiB YAML size limit. The selected workflow must be a regular
Git blob, not a symlink or submodule. The loading step reads no instructions and
does not acquire a worker workspace.

Malformed locators, a missing branch/file, name mismatch, and invalid definitions
reject submission before starting Temporal. Gateway/network/timeouts are service
errors rather than invalid workflow errors. Error messages identify the failing
stage without exposing credentials. Valid repeated job IDs continue addressing
the first accepted execution; they never replace its frozen configuration.

## Independent worker configuration

Provide a small deployment-owned `config/workers/` directory, selected with
`WORKER_DIR` (default `config/workers`). Bundle the defaults in the runtime image;
this does not require restoring the homelab ConfigMaps or catalog mounts removed
by the previous change. Each `<worker-id>.yaml` supplies its queue,
revision, optional workspace owner, and explicit operation list. Its filename is
the worker ID. Reuse the current worker descriptor fields and validation.

The API reads those descriptors at startup to validate operations and resolve
routing. Each worker selects its descriptor using `WORKER_ID`, constructs the
dependencies it needs, and registers its handlers through the existing typed
registration code. Neither startup path reads workflow YAML. Restart services to
apply descriptor changes, as with current deployment configuration.

Workflows retain `step.worker` references such as `coder`, `reviewer`, and `github`.
Remove the workflow-level `workers` declarations: queues, revisions, operation
availability, and storage ownership belong to deployment configuration. Preserve
unknown-worker/operation rejection, unique queues, required workspace owners,
same-worker checkout bindings, and all existing graph and result-contract checks.
Every worker exposing `agent.run` still registers implementation, review, and
report handlers. Credentials, native model settings, tools, and volumes remain
deployment-owned.

## Migration and affected areas

- Refactor `internal/definition` to validate one fetched definition against the
  independent worker descriptors rather than a startup workflow catalog.
- Add repository workflow loading and source metadata; adapt shared submission
  preparation, HTTP/A2A validation, and CLI requirements.
- Change worker startup to use `WORKER_DIR`; retain existing registration code.
- Move instruction loading and prompt path labels to `.midnight/instructions/`.
- Keep example workflow YAML in `config/workflows/` as templates for target repos;
  remove worker declarations and stop using that directory as runtime discovery.
- Add independent worker defaults and update Compose, CI/mock stacks, fixtures,
  README, and active architecture/contract documentation. Mock submissions load
  workflows from their local Git fixture through its existing test transport.
- Update the report-only triage example to provide repo and base branch for
  workflow discovery even though its agent step needs no repository checkout.

This spec covers this application repository. External deployment changes,
publishing, and rollout are separate work. Historical specs remain historical.

## Verification

Test repository workflow selection against a local Git remote with different
definitions on different branches. Verify the requested branch and name are used,
the resolved definition survives later branch changes, and missing or malformed
files reject submission. Cover cancellation, fetch failure, size limits, invalid
paths, and temporary-directory cleanup without contacting the live gateway.

Verify API and worker startup without any workflow catalog, correct typed handler
registration, and rejection of unsupported worker/operation bindings. Exercise
HTTP and A2A submissions with the same locator requirements and frozen source
metadata, including repeated accepted job IDs.

Update instruction confinement tests for the new root and preserve candidate
review, retry, commit recovery, and workspace ownership coverage. Run the existing
Go tests, race checks, vet, Compose validation, and isolated mock recovery/replay
integration with workflow files committed to its target repository.
