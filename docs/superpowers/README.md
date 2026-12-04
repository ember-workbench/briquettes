# Historical Superpowers records

These specs, plans, and verification records preserve earlier design and
implementation evidence. Embedded instructions to invoke Superpowers, resume
an old branch, or use its execution process are historical and superseded by
`AGENTS.md` and [the local issue tracker](../agents/issue-tracker.md).

New specs and tickets live in `.scratch/<feature>/`. Current behavior is
documented in the owning guides listed in `AGENTS.md`. Keep historical links
stable. Check current code and verification records before proposing follow-ups;
create tickets only for work the user selects.

## Handover audit: 2026-12-04

This is a source-and-record audit on `chore/pocock-skills-setup`, based on
`9a22acd`. Historical test results below are reported evidence; this setup
change does not rerun application checks or establish live-service readiness.

| Record | Disposition and evidence |
| --- | --- |
| [Foreman-led coordination](plans/2026-11-14-kagent-foreman.md) | Completed historical design, subsequently superseded by conversation-first MCP coordination in `internal/mcpserver` and `internal/coordination`. Do not recreate structured foreman decisions or retired researcher roles. |
| [Conversation-first intake](plans/2026-11-15-conversation-first-intake.md) and [handoff](plans/2026-11-15-conversation-first-intake-handoff.md) | Plan records completed implementation; current expert message tools and retained work-item coordination exist. The stopped-handoff instruction is historical. |
| [Expert communication](plans/2026-11-21-expert-communication.md) | Execution outcome records implementation and review. Current tools, expert routing, and tests exist; Helm distribution later removed triage/researcher roles. |
| [Shared sandbox](plans/2026-11-21-shared-sandbox.md) | Execution record and current `internal/sandboxes`, coordination sandbox workflow, kagent adapter, and tests establish implementation presence. Binary handling and live runtime limits remain qualifications, not instructions to reinstate the old file APIs. |
| [Native A2A continuation](plans/2026-11-22-native-a2a-continuation.md) | All checkboxes are unchecked, but the final section records implementation and verification. Current `request_id` contracts, event deduplication in `response_ready.go`, `TestTargetedContinuationUsesBothNativeIDsAndRejectsTerminalTasks`, and `TestContinuationRetainsRequestAndDeliversSuccessiveNotices` support that outcome. No duplicate tickets. |
| [Workflow cancellation](plans/2026-11-22-workflow-cancellation.md) | Completed execution record; `internal/kagent/cancellation.go`, `internal/coordination/cancellation.go`, and cancellation tests exist. Later web work adds the public cancellation endpoint and durable intent. |
| [Sandbox local-tool parity](plans/2026-11-22-sandbox-local-tool-parity.md) | Explicitly superseded helper architecture. Current `sandbox_files.go` uses kagent file APIs; keep the current implementation. The independently documented harness timeout gap remains a historical qualification. |
| [Expert pull requests](plans/2026-11-29-expert-pull-requests.md) | Completed evidence; `skills/briquettes/shared/manage-pull-request/` and role bindings exist. Live provider/GitHub acceptance was not established by historical checks. |
| [Foreman workflow skills](plans/2026-11-29-foreman-workflow-skills.md) | Completed record; nested role skills and chart bindings exist. No duplicate extraction tickets. |
| [Helm distribution](plans/2026-11-29-helm-distribution.md) | Chart, Flux example, and CI publication configuration exist. The historical deployment-repo step cannot be verified from this checkout. |
| [Web workspace](plans/2026-12-03-web-workspace.md) | Unchecked plan is superseded by its [verification record](verification/2026-12-03-web-workspace.md), current React/API/static-serving code, and commits `7f9c499` and `9a22acd`. Explicit follow-ups and rendered acceptance remain historical notes pending user selection. |

The [agent-prompts design](specs/2026-11-22-agent-prompts-design.md) is historical
input to the later role prompts and workflow skills; use the current chart
prompts and `skills/` as implementation evidence rather than reapplying it.

## Follow-up selection

No tickets are carried over from the historical records. Deferred designs,
verification gaps, and deployment qualifications remain in their original
documents for reference. The user chooses which, if any, become current work.

## Execution state and exclusions

The setup branch has no `.superpowers/` directory and no tracked files under
that path. No execution state was deleted or imported. If local state is later
recovered, inspect progress records for decisions and unresolved findings before
removing it; browser server state is not a source of ticket completion.

Older out-of-scope items (authentication hardening, private Git authentication,
binary-file presentation, general recovery tooling, and standalone investigation
workflows) are not automatically approved backlog. The original sandbox's
512-byte sniffing caveat does not describe the current `FormatRead` path, which
formats bounded text with invalid UTF-8 replacement. Re-evaluate the current
contract before proposing binary handling changes.

Historical companion homelab changes and deployment results are not verified
here. Live-service checks remain opt-in under `docs/development.md`.
