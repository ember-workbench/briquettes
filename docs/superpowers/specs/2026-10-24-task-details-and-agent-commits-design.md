# Task details and agent commits

## Intent and agreed behavior

Split the requested work into a short title and optional description. Preserve
agent explanations in Git alongside a concise commit subject. The application is
early in development and has one production workflow; update its callers together
without supporting legacy submission aliases.

- Workflow inputs become required `task_title` and optional `task_description`.
- Both fields enter implementation and review prompts. A title alone is sufficient;
  omit the description section when its value is absent or blank.
- The dashboard uses a text input for the title and a textarea for the description,
  and labels runs with their task title.
- The task title supplies the PR title. The implementation summary remains the PR body.
- Implementation and review results use required `commit_title` instead of
  `commit_message`, alongside their existing summary and review feedback.
- Application code builds the Git message as a subject, blank line, `Summary:`
  section, and an optional `Review feedback:` section containing the review's
  returned feedback. Do not copy incoming feedback into a coder's message: its
  summary explains what it did in response.
- Every successfully completed implementation or review visit creates and pushes
  a commit, including when its tree is unchanged. Failed agent calls do not create
  commits. Retrying a completed visit must recover the same commit.
- The report result contract receives task title/description too, but remains
  read-only and does not produce a commit title or commit.

## Approach

Use structured task inputs and structured agent results, composing the final
message once in application code before the existing mechanical commit phase.
This is the approach accepted in the conversation. A legacy `task` input adapter
adds unnecessary early-development compatibility. Asking agents to repeat their
summary in a separate commit body risks omission and divergence.

The existing shared implementation/review execution path remains responsible for
checkout, agent invocation, message assembly, commit, and push. Git persistence
continues accepting a complete message without depending on agent result types.

## Implementation choices

These details are engineering choices for the implementation plan:

- CLI: replace positional task text with explicit `--title` and optional
  `--description`; keep repository, workflow, branch, issue URL, and transport flags.
- Agent commit titles are nonblank, single-line UTF-8, at most 256 bytes, without
  NUL bytes. Prompt instructions request Conventional Commits; do not introduce a
  new Conventional Commit parser.
- Keep the independent 16 KiB summary and feedback budgets. Raise the complete
  mechanical commit message ceiling from 8 KiB to 34 KiB, enough for both maximum
  bodies, a title, and section separators. Reject oversize/invalid data rather
  than silently truncating it.
- Keep the current task string size budget of 16 KiB per input and existing PR
  title normalization. No generic workflow constraint or UI metadata system.
- Show historical run labels using `task_title`, then old `task`, then workflow.
  Historical output rendering may likewise read old `commit_message`. These are
  display fallbacks, not accepted submission aliases.

## Constraints and boundaries

Keep REST's generic string-map input envelope and existing A2A metadata envelope.
Update OpenAPI examples before changing callers; regenerate using the pinned tool.
Do not edit generated files by hand. No database migration or new dependency.
Update test-only report workflows and mocks to the new agent contract too.

Do not promise replay/resumption compatibility for old in-flight executions or
old accepted agent receipts after these contract changes. Deploy with old runs
drained and API, workers, CLI, and workflow configuration upgraded together.
Historical stored execution data remains readable without rewriting snapshots.

An empty reviewer commit changes the SHA after CI. The existing workflow checks CI
before review and ends on approval, even though reviewers can already edit code.
This change preserves that order: approval does not assert CI passed on the newly
published review commit. The exact-SHA review-input guard must remain intact.
Adding post-review CI is outside this design and should not be implemented as an
unbounded review/commit/check loop.

## Acceptance

Title-only and detailed tasks reach both coder and reviewer; PR titles and run
labels use the short title. Both agent types produce commits whose bodies retain
their returned summaries and any returned review feedback. Unchanged trees create
new children; retries do not create additional children. Existing commit intent
recovery, branch identity, and dirty-workspace protection continue to hold.
