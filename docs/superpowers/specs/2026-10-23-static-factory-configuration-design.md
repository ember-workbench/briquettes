# Static factory configuration and workflow triggering

Status: Draft for review

## Intent and scope

One Briquettes installation is one factory. Git-managed deployment
configuration defines the available repositories, workflow templates, and worker
capabilities. The database records execution activity. Configured entities exist
before their first execution and are available to the UI immediately.

The first version moves the existing software-change workflow and its instructions
out of target repositories, adds a configured repository catalog, and lets the UI
trigger that workflow. Repository navigation leads to the existing execution
progress and terminal/event view.

This is a single-tenant installation. Separate factories, project entities,
multi-repository workflows, repository-specific graph overrides, schedules,
general-purpose workflows, and automatic self-improvement are outside this version.
The model leaves room for them without requiring them now.

## Approaches

Three configuration delivery approaches were discussed:

- Application YAML mounted through Kubernetes ConfigMaps, or ordinary files for
  Compose and local processes. The application owns schema validation and reference
  resolution. This is the selected direction because it preserves portability and
  fits static configuration managed through Git.
- Kubernetes custom resources. These could make individual entities manageable
  through the Kubernetes API, but introduce a Kubernetes API contract that this
  version does not need.
- A Kubernetes controller managing worker infrastructure. This would become useful
  if factory configuration must provision and maintain containers or storage.
  Kubernetes and Compose continue owning those resources directly.

For ownership, the selected direction is static configuration as the authority.
Seeding editable database settings would create competing ownership after edits.
Combining static defaults with database overrides would require precedence and
reset semantics. Neither is needed for the agreed IaC workflow.

## Configuration ownership and identity

The configuration contains three logical catalogs:

| Catalog | Defines | References |
| --- | --- | --- |
| Workflow templates | Inputs, steps, routes, execution limits, default inline instructions | Worker IDs |
| Repositories | Repository URL, base branch default, named workflows and instruction overrides | Template IDs |
| Workers | Supported operations, Temporal queue, revision, workspace owner | Existing implemented operations |

IDs are stable, human-authored configuration keys. They are independent of file
paths, display labels, and repository URLs. References use IDs. Renaming an ID
replaces its identity; changing settings under an existing ID updates its definition.
Template IDs identify reusable definitions. Workflow IDs identify named uses of
a template within one repository; the pair of repository ID and workflow ID
selects that configuration. Job IDs and Temporal Run IDs identify execution
activity.

Each repository defines named workflows referencing a shared template through
`template:`. Several workflows in one repository may use the same template for
different purposes. Each may replace instructions for selected agent steps; an
omitted override retains the template's default. Overrides are keyed by step ID
and replace the entire instruction text, rather than appending implicitly. Reject
unknown step IDs and overrides on non-agent steps at startup. Graph, worker,
routing, and policy overrides remain outside this version.

Repository context supplies the URL and base branch; the user supplies task inputs
such as the task and working branch. Input defaults specific to a named workflow
are deferred; instruction overrides are included.

The main `factory.yaml` contains repository entries and worker capabilities.
Shared templates live in separate `workflow-templates/*.yaml` files.

## Configuration structure

The proposed deployment-owned file layout is:

```text
config/
  factory.yaml
  workflow-templates/
    software-change.yaml
```

The API reads `FACTORY_CONFIG` (default `config/factory.yaml`) and `WORKFLOW_TEMPLATE_DIR`
(default `config/workflow-templates`). Each worker reads the same `FACTORY_CONFIG` and
selects its entry under `workers` using `WORKER_ID`. Workers do not need the
workflow files mounted to load their capabilities. Kubernetes ConfigMaps or Compose bind mounts provide these same
files. Kubernetes manifests continue supplying private agent settings and container
resources separately.

`factory.yaml` contains repository and worker entries. Their map keys supply
repository and worker IDs. Each repository's `workflows` map supplies its workflow
IDs and references template IDs. Template filenames supply template IDs, so
`workflow-templates/software-change.yaml` defines the template `software-change`
without repeating a `name` field. Each template file keeps its steps and default
inline instructions together.
The following is a complete example of the proposed configuration, not an already
implemented configuration format.

`config/factory.yaml`:

```yaml
schema_version: 1

repositories:
  homelab:
    url: https://github.com/example-org/project-18.git
    base_branch: main
    workflows:
      maintenance:
        template: software-change
        instructions:
          implement: |
            Make a focused maintenance change using the repository's conventions.
          review: |
            Check operational compatibility and the relevant validation.
      new-feature:
        template: software-change
        instructions:
          implement: |
            Implement the requested feature and add appropriate test coverage.
          review: |
            Check the requested behavior and regression coverage.

  briquettes-demo:
    url: https://github.com/example-org/project-20.git
    base_branch: main
    workflows:
      software-change:
        template: software-change

workers:
  coder:
    queue: factory-v1-coder
    revision: "1"
    workspace_owner: coder
    operations: [agent.run]

  reviewer:
    queue: factory-v1-reviewer
    revision: "1"
    workspace_owner: reviewer
    operations: [agent.run]

  github:
    queue: factory-v1-github
    revision: "1"
    operations: [github.pr.create, github.ci.inspect]
```

`config/workflow-templates/software-change.yaml`:

```yaml
schema_version: 1
start: implement
outcomes: [approved, changes_requested]

inputs:
  repository:
    type: repository_url
    required: true
  base_branch:
    type: git_branch
    required: true
  working_branch:
    type: git_branch
    required: true
  task:
    type: string
    required: true
  issue_url:
    type: url

defaults:
  timeout: 15m
  schedule_timeout: 45m
  attempts: 2
  max_visits: 1
  on_limit: end:changes_requested

steps:
  - id: implement
    operation: agent.run
    worker: coder
    max_visits: 3
    with:
      result_contract: {value: implementation}
      repository: {from: inputs.repository}
      base_branch: {from: inputs.base_branch}
      working_branch: {from: inputs.working_branch}
      candidate: {from: incoming.candidate}
      task: {from: inputs.task}
      issue_url: {from: inputs.issue_url, default: ""}
      feedback: {from: incoming.feedback, default: ""}
      instructions:
        value: |
          Implement the requested task using the repository's guidance
          and existing conventions. Run the appropriate checks and
          address any supplied review or CI feedback.
    routes:
      completed: pull-request

  - id: pull-request
    operation: github.pr.create
    worker: github
    max_visits: 3
    with:
      candidate: {from: incoming.candidate}
      base_branch: {from: inputs.base_branch}
      title: {from: inputs.task}
      body: {from: incoming.summary}
    routes:
      completed: checks

  - id: checks
    operation: github.ci.inspect
    worker: github
    max_visits: 3
    timeout: 1m
    schedule_timeout: 5m
    poll:
      outcome: pending
      interval: 30s
      timeout: 30m
    with:
      candidate: {from: steps.implement.candidate}
    routes:
      passed: review
      failed: implement

  - id: review
    operation: agent.run
    worker: reviewer
    max_visits: 3
    with:
      result_contract: {value: review}
      task: {from: inputs.task}
      issue_url: {from: inputs.issue_url, default: ""}
      candidate: {from: steps.checks.candidate}
      checks: {from: steps.checks.checks}
      instructions:
        value: |
          Review the candidate against the requested task and repository
          guidance. Check correctness and relevant tests. Explain any
          requested changes with concrete evidence.
    routes:
      approved: end:approved
      changes_requested: implement
```

`repository` and `base_branch` remain workflow inputs because the existing steps
bind them explicitly. The application supplies both from the selected repository
entry; they are not editable submission fields. The task, working branch, and
optional issue URL come from the New run dialog or another caller.

The instruction text above illustrates shared guidance. Production instruction
default wording is authored in each template YAML file in Git. Repository workflow
instruction overrides live in `factory.yaml`. Neither requires separate Markdown
files.

The `workers` map replaces the separate worker YAML files. Its keys are referenced
by `steps[].worker` and selected by `WORKER_ID`. Queue, revision, workspace owner,
and operations retain their existing meanings.

A submission references the configured repository ID and that repository's named
workflow ID; the server resolves its `template` reference. The root
`repository` value is an ID; the resolved workflow's `inputs.repository` value is
the configured Git URL:

```json
{
  "repository": "homelab",
  "workflow": "maintenance",
  "inputs": {
    "task": "Update the Jellyfin configuration",
    "working_branch": "fix/jellyfin-config"
  }
}
```

## Portable worker configuration

Worker configuration declares capabilities and routing. Go code implements those
operations and their underlying Temporal activities; YAML cannot define new
functions. A worker process selects its configuration using its worker ID.
The API uses the same catalog to validate and route workflow steps.

Homelab manifests continue owning Deployments, native agent settings, credentials,
storage, resource limits, and process environment. Today they select worker IDs
while the application image supplies the matching worker configuration. The new
deployment-owned `factory.yaml` supplies those application worker entries through
mounts, replacing the image-bundled worker files.

Kubernetes delivers files through ConfigMaps; Compose mounts equivalent files;
local processes read files directly. The application requires no Kubernetes API,
CRD, or controller. Deployment credentials remain outside public catalog responses
and execution snapshots.

## Catalog queries and runtime storage

Configuration establishes what exists and can be selected. Repository lists and
filters start from the configured catalog, including repositories with zero runs.
Runtime queries attach history where available. An unused repository has an empty
history rather than being absent.

The database does not seed independently editable workflow, repository, or worker
definitions. A persisted catalog copy, if useful, is derived from configuration.
Execution records retain the repository ID, selected repository workflow ID,
resolved template ID, inputs, workflow and worker metadata, effective instructions,
and configuration provenance. Preserve the existing
snapshot/digest boundary so changes do not alter accepted executions.

Removing a configured entity prevents new selections but does not remove history
or invalidate running executions. Historical detail views use recorded snapshots.
The repository selector used to choose what to view is populated from configuration,
including repositories with zero executions. Removing a repository removes it from
that selector, even when it has execution history. Retaining history does not add
the repository back into the configured catalog. How users discover history for
removed repositories is deferred; this version does not require a separate
historical repository browser. Recorded execution details remain readable without
a current configuration entry.

Existing URL-based records must remain readable even when they predate configured
IDs; migration and query details are left to the builder. A future GitHub App may
provide external repository identity and installation/access relationships. Keep
the configured ID distinct from the repository URL and any future provider ID;
do not require a GitHub App or design its synchronization in this version.

## Loading and submission

As an implementation proposal, load and validate configuration at startup and
activate changes through deployment rather than live reload. Reject duplicate IDs,
unknown references, invalid workflows, and unsupported worker/operation selections
before serving submissions. API and workers must use compatible worker configuration;
retain existing revision checks without introducing automatic version negotiation.

Submission resolves a configured repository ID and one of its named workflow IDs,
then resolves the referenced template and applies instruction replacements to a
copy before input validation and freezing. Target
repositories no longer supply workflow YAML or instruction Markdown files, and
workflow lookup no longer fetches the target repository. The existing Git execution
behavior continues: configuration pins instructions and process, while checkouts
retain the current branch and candidate semantics.

As an implementation proposal, configured repository context owns repository URL
and base branch for this version; clients cannot replace them through task inputs.
Unknown or disabled selections fail validation. Validate declared task inputs,
resolve the complete configuration, freeze the snapshot, and then start the
Temporal workflow through the existing application boundary. Preserve duplicate
submission behavior and explicit execution identity.

REST changes begin in OpenAPI and regenerate the wire types, routing, and clients.
CLI and A2A callers must use the same selection and resolution rules as the UI;
the builder chooses the rollout strategy and updates affected clients and docs.

## Repository work areas in the UI

A repository work area is navigation and presentation, not a shared filesystem
workspace. It shows repository context, a New run action, and execution history.
The first version offers the existing software-change workflow through the New
run dialog.

Use path segments with stable configured repository IDs rather than GitHub URLs
in query parameters: `/repositories/<repository-id>` opens the repository's Runs
view, `/repositories/<repository-id>/runs` opens history, and
`/repositories/<repository-id>/runs/<job-id>` for an execution. Direct links and
refreshes restore the selected view; back and forward follow navigation history.
No compatibility with previous query-parameter links is required.

The current mock places the repository selector in the shared top navbar. Runs is
the initial repository view: the sidebar contains the single run list, and the
right pane shows the selected execution's progress and output. Selecting a
repository opens its latest run, or an empty state if it has none. There is no
separate overview or duplicate run list in the right pane. Switching repositories
from an execution opens the other repository's Runs view. Additional repository
views can extend these routes later, without adding Metrics or other new sections
in this version. This UI direction was agreed during mock review on 2026-10-23.

The empty state also offers a New run button opening the same workflow-selection
dialog as the sidebar action.

The throwaway mock preserves the current dashboard styling. It uses sample data,
including real run metadata, with illustrative agent output and simulated
submissions. It is not production UI code. The agreed interactions are top-navbar
repository selection, a single sidebar run list, automatic selection of the latest
run, execution output on the right, and a generic New run dialog that selects the
workflow and collects inputs. The local mock is stored under `output/ui-mock/`.

The user selects a repository, then uses the sidebar's New run action. The dialog
lets the user select a named repository workflow and collects its declared task inputs.
The right pane shows execution details or an empty state, without a competing
workflow-specific Run card. On acceptance, the UI opens the execution view. Each
execution owns its
progress and terminal/event output. Workers retain their existing isolated
workspaces for execution and step visits.

The output action is named Jump to top. It scrolls to the top of retained output
and pauses auto-follow without resetting the selection, clearing events, or
reconnecting the stream. Jump to latest resumes following.

The current dashboard has no write controls and public read routes. Workflow
triggering through the UI and submission API will not require authentication in
this version. Keep existing authentication on history intake. This decision does
not change authentication on other endpoints. Proper login and API authentication
are deferred; the Run flow needs no browser credential handling or embedded
deployment credentials.

A repository is not called a project in the model. Future projects could group
multiple repositories. The first version does not reserve a project hierarchy or
attempt to execute one workflow across several repositories.

## Validation and remaining implementation choices

Verify configuration loading and reference validation, catalog entries with no
history, selection restrictions, resolved snapshots, and continued historical
reads after configuration changes. Exercise the existing software-change path
with deployment-owned inline instructions and verify the UI submission flow,
unauthenticated workflow submission, continued authentication on history intake,
and generated API contracts. Verify equivalent configuration
loading with mounted Kubernetes-style files and Compose/local files.

Implementation planning uses the configuration structure above and owns catalog
API shapes, repository ID
persistence and legacy-history association, deployment rollout, and detailed UI
layout. Existing execution and recovery
contracts should be reused. No product code changes are authorized by this draft.
