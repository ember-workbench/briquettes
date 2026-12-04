# Issue tracker: Local Markdown

Track issues and specs in version-controlled files under `.scratch/`.

## Layout

- Feature: `.scratch/<feature-slug>/`
- Spec: `.scratch/<feature-slug>/spec.md`
- Tickets: `.scratch/<feature-slug>/issues/<NN>-<slug>.md`,
  numbered from 01, one file per ticket.
- Comments: append under `## Comments`.

Publishing means creating the corresponding file. Fetching means
reading the referenced file; clarify ambiguous ticket numbers.

## Status and completion

Record `Status:` near the top of each ticket.

Use the triage values in `triage-labels.md` before implementation.
Set `Status: claimed` before starting work.
Set `Status: done` when acceptance criteria are met and required
verification passes. Record the result, verification evidence,
and relevant commit references under `## Completion`.

Keep completed tickets at their original paths.
Use `Status: wontfix` for work deliberately declined, with the reason.
When a skill says to close or resolve a completed ticket, use `done`.

## Wayfinding

The effort map is `.scratch/<effort>/map.md`, containing Notes,
Decisions-so-far, and Fog. Child tickets use the ticket layout above.

Record `Type: research`, `prototype`, `grilling`, or `task`.
Record dependencies as `Blocked by: NN, NN`. A ticket is unblocked
when all listed dependencies are done.

Choose the lowest-numbered unresolved, unblocked, unclaimed ticket.
Treat `done` and `wontfix` as closed; a `wontfix` dependency requires
revisiting the dependent ticket before proceeding.
Claim before working. On completion, set `Status: done`, append
`## Answer`, and add a summary and link to the map's Decisions-so-far.

## Superpowers handover

Treat `docs/superpowers/` and any local `.superpowers/` state as
historical evidence. Their embedded skill invocation instructions
are superseded by the current repo configuration and available skills.

When resuming historical work, compare its spec, plan, verification
records, and current implementation. Present candidate follow-ups for the
user to select before importing them into local tickets. Link source records
for selected work. Unchecked boxes alone
do not establish unfinished work. Preserve the historical records.

Read `docs/superpowers/README.md` for the initial handover audit.
