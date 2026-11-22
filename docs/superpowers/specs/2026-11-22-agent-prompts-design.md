# Agent prompt revision

## Intent

Improve the foreman, spec, implement, and review prompts using useful procedures
from the checked-in Warp prompts, adapted to Briquettes's existing contracts.

## Decisions

- Omit triage and researcher by removing their send/response tools from the
  foreman's Homelab allowlist. Keep their Briquettes implementations and required
  configuration bindings intact. Describe only the three active experts in the
  foreman prompt.
- Foreman owns initial assessment, user communication, delegation, and explicit
  work-item completion. Involve spec when consequential decisions remain; clear
  requests can go directly to implement.
- Handoffs carry relevant requirements, decisions, and findings. Continue work
  with the expert conversation that already has the context.
- Spec resolves consequential ambiguity and produces a specification scaled to
  the request, with observable acceptance criteria.
- Implement makes and verifies actual changes in the shared checkout. Revisions
  stay on the same branch.
- Review independently checks the change against requirements and reports
  findings to foreman. Run review once per work item. Implement addresses the
  findings and reports verification; do not dispatch a second review.
- Foreman routes findings requiring user judgment to the user before handoff.
- Preserve publication of a non-base branch when requested, with no PR creation
  or merging. Preserve Briquettes's goal-based explicit completion.
- Use the same standard Go image already selected by this repository's Dockerfile
  for the sandbox workload, pinned by digest as required by kagent. Keep the
  existing sandbox setup otherwise unchanged. No custom image build is needed.

## Prompt approach

Use a focused rewrite rather than small wording edits or a wholesale Warp copy.
Bring over useful role procedures and handoff expectations. Do not repeat tool
schemas, tool descriptions, basic coding knowledge, or kagent implementation
mechanics. Keep prompts focused on role responsibilities and project policy.
Retain existing attribution notices and leave the upstream snapshot unchanged.

## Files and verification

Edit the four canonical prompts under `config/agents/` and correct the stale
prompt guidance in `docs/development.md`. Homelab owns the deployed prompt copies,
foreman tool allowlist, and sandbox workload image. No Briquettes API or tool changes
are required.

Check consistency with existing tool contracts and the decisions above. Render
Homelab configuration locally after changes. After rollout, verify `go version`
in a fresh sandbox; cluster access requires explicit permission under Homelab's
instructions. No tests that merely assert prompt wording are needed.
