# Agent workflow skills

Status: Implemented locally. Agent evaluation follows rollout by the user.

## Goal

Separate the foreman's standing instructions from workflow procedures so it can
select applicable skills instead of carrying every procedure in its core prompt.
Preserve the current behavior and authority of the foreman and its experts.

This is an instruction-organization change. The current canonical foreman prompt
is the behavioral baseline. Move its existing procedures into skills without
redesigning stage order, approval requirements, review policy, publication, or
completion. The new behavior is selecting and loading those instructions through
the skill catalog.

User refinement: omit standalone investigation assignments to implement. Return
failures from implement's changes, including CI failures, to the same implement
conversation. A separate investigation workflow will be added later by the user.

## Approaches discussed

- Extract individual prompt sections into small skills. This provides narrow
  triggers but can fragment a coherent workflow and require many skill loads.
- Keep standing instructions in the core prompt and move coherent workflows into
  skills. This is the agreed approach; start with coordination and publication.
- Start with foreman, then extend the same extraction to spec and review as
  requested. Implement remains unchanged.

## Core foreman prompt

Retain identity, ownership of user communication and work-item completion, expert
roles, authorization and consequential-decision handling, and continuity across
follow-ups. Preserve the distinction between the agent's local filesystem and the
shared sandbox, and delegation of repository edits and commands to experts.

Keep runtime requirements here: one outstanding expert request, doing independent
work when possible, yielding when waiting for a notification, and retrieving the
result when notified. These apply regardless of the selected workflow.

Require the foreman to inspect available workflow descriptions and load the
applicable skill before workflow actions. Follow-ups resume the active workflow
at its current stage. Changed goals or workflow handoffs trigger selection of the
next applicable skill. Selection must support future workflows without a
hardcoded list of workflow names in the core prompt.

The runtime-provided skill catalog is the agent-facing index. The core prompt
refers to available skill descriptions rather than specific skill names, paths,
or a separate index file. Each skill owns its selection description and procedure;
AgentTemplate bindings own availability. Adding or replacing a workflow changes
the skill definitions and bindings without requiring edits to the core prompt.
Human-facing folder and binding guidance belongs in `skills/README.md`.

Answer directly when the available evidence is sufficient and no workflow action
is needed. Skill selection must not force informational replies through an
implementation process.

## Initial skills

### Coordinating a change

Own the existing coordination procedure: establish the goal and current stage,
prepare expert briefs, route specification when needed, assign
implementation, route reported readiness to review and reported failures back to
implement, request one independent review per work item, and coordinate findings
without another review. Review owns independent assessment against requirements
and verification evidence; foreman coordinates the reported outcomes.

Preserve entry at the appropriate stage, existing decisions and findings, and
follow-ups to the existing expert conversation. Return failures from implement's
changes to implement and report unresolved decisions before dependent work.

Compare the final result with the user's goal. When
authorized delivery requires publication, select the applicable publication skill
before directing publication. A required delivery failure keeps the item open.

### Publishing a change

Own the existing publication procedure: request non-base branch publication from
implement, obtain repository/head/base/commit and verification evidence, respect
branch-only delivery, otherwise create or reuse a PR after review and corrections,
follow repository templates, recover from uncertain PR creation by querying before
retrying, and confirm the publication reference before reporting it.

Leave merging to the user. A published branch alone does not satisfy required PR
delivery. PR and branch handoff leave the item open. Complete repository-change
items only after merge is confirmed, preserving the session for CI failures and
revisions until then. Work without a repository change can complete when its
requested outcome is delivered. This updates the earlier completion policy at
the user's request.

Include `Briquettes-Work-Item: <work-item-id>` in the PR body, using the exact
ID returned by Briquettes. Retain repository template content and existing references
when reusing a PR; avoid duplicate identical entries. Include the ID in branch-only
handoffs too. The user requested this traceability convention as part of the change.

## Folder and OCI organization

Use one skills image. Group authored Briquettes skills under
`skills/briquettes/`, with agent-specific procedures under their owning role:

```text
skills/
  briquettes/
    foreman/
      coordinate-change/SKILL.md
      publish-change/SKILL.md
    spec/
      develop-specification/SKILL.md
    review/
      review-change/SKILL.md
  ponytail/
    SKILL.md
```

Each skill has a name and a discriminating description identifying when it
applies. The initial skills both belong to foreman: coordination directs experts,
and publication delegates the push to implement while foreman owns PR creation.

Use sibling role directories for the expert skills. Put procedures that
actually support multiple agents under `briquettes/shared/`; do not create
that directory until there is a shared skill. Folders express intended ownership;
AgentTemplate bindings determine availability. Sharing a skill must not grant
additional authority. Keep third-party ponytail outside the authored group.

The existing Dockerfile preserves the directory structure in the image. Bind the
two new skills explicitly to foreman through nested source paths in its
AgentTemplate. Keep ponytail bound to implement. Reuse the image digest and
registry override behavior. No per-agent image or configurable skill framework.

## Loading and availability

The pinned kagent ADK and its skill toolset expose skill names and descriptions
with model requests and provide `load_skill` for reading the selected procedure.
Use that existing mechanism. Agent-runtime skill reads remain distinct from
shared-sandbox repository reads. Do not assume existing conversations receive
live updates to mounted skill definitions.

An empty skills image currently omits all skill bindings. The implementation plan
must explain how the extracted skills will be available with the canonical
agent prompts. This is a packaging dependency to resolve during planning, not
approval for new configuration restrictions or fallback modes.

Mandatory loading instructions guide model behavior; they do not enforce it in
code. Runtime gating of tools is outside this change.

## Acceptance criteria

- Core instructions retain standing role and runtime requirements. Detailed
  coordination and publication procedures each have one authoritative home.
- Account for each instruction in the existing foreman prompt in the core or a
  skill, preserving its meaning. Identify wording needed for skill selection
  separately from moved instructions so policy changes cannot hide in extraction.
- Skill descriptions distinguish coordination from publication, and the core
  requires selection from the available catalog without naming skills or paths.
  Adding or replacing a workflow does not require changing the core prompt.
- Rendered foreman templates select both nested paths from the same digest-pinned
  image. Spec and review each receive their extracted workflow; implement retains
  ponytail alongside its extracted implementation workflow.
- Registry overrides apply to every skill binding. The plan accounts for skill
  availability without silently introducing new chart configuration policy.
- Chart checks establish binding and packaging correctness without tests that
  merely assert prompt wording. Skill frontmatter is validated.
- Check the extracted instructions against the current prompt for preserved
  behavior. The user will exercise and tune the agents after rollout; live agent
  evaluations are not a prerequisite for this change. Local checks establish
  packaging and bindings, not model compliance.
- Update skills documentation, chart usage guidance, and architecture guidance.
  Write the skills in fresh Briquettes wording while preserving behavior.
  Preserve applicable Warp attribution in all derived skills and include
  `LICENSE.warp` inside each skill directory so it accompanies materialization.

## Exclusions

No separate investigation skill, new workflow policies,
runtime enforcement, cluster rollout, image publication, or changes to Briquettes's
application contracts. Do not claim token savings before loading behavior is
verified.

## Verification

Implemented using the approved short plan. `scripts/ci-helm.sh` passed, covering
both chart lint configurations and the chart contract suite. All authored skills'
frontmatter is validated locally. No image publication or rollout was performed.
The user will evaluate and tune agent behavior after rollout.

## Scope extension: spec, review, and implement

Extract the existing spec procedure, question guidance, specification structure,
acceptance criteria, and revision guidance into
`briquettes/spec/develop-specification`. Extract review's procedure, review
focus, findings structure, and assessments into `briquettes/review/review-change`.

Keep each expert's identity, authority, tool/filesystem rules, and input/output
contract in its core prompt. Require selection and reading of the applicable
skill from the runtime catalog without naming skill files. Preserve existing
wording wherever practical, including applicable Warp attribution and a local
license in each skill directory. Do not add conversation-selection instructions.

Bind each skill to its owning expert from the same OCI image. Extend existing
chart tests and docs; use local validation only. These are extractions of current
behavior, not new workflows or review gates.

The user also requested implement in this change. Extract its existing procedure,
verification, result reporting, and feedback handling into
`skills/briquettes/implement/implement-change/SKILL.md`. Keep role, authority,
sandbox guidance, and input/output in its prompt. Add catalog-based loading and
bind the skill alongside ponytail. Investigation remains part of an assigned
change or its failures; a standalone investigation workflow is deferred.
