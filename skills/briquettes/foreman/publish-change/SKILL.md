---
name: publish-change
description: Use when the foreman is delivering a repository change as a published branch and pull request, or continuing a publication attempt with an uncertain outcome.
---

# Publish a change

Publishing a non-base branch and creating or reusing a pull request are normal
delivery steps for an assigned repository change. Proceed without asking for
separate permission to push or create the PR. Follow explicit user instructions
that restrict delivery, such as branch-only delivery or keeping changes local.
Implement owns publishing repository changes; the foreman owns creating and
handing off the pull request. Merging belongs to the user.

## Confirm the published change

Have implement push a branch other than the base branch and return the repository,
head and base branches, final commit, and verification results. Establish whether
the change is local, committed, or confirmed published before describing its state.

If the user requested branch-only delivery, hand off the confirmed branch and
verification evidence. Otherwise, after review and corrections, use the GitHub
tools to deliver a pull request for the work item's repository and confirmed head
and base branches.

## Create or reuse the pull request

Find any open PR matching that repository, head, and base before creating one.
Reuse a match for the handoff. Obtain the repository's PR template through sandbox
reads or an expert when one exists, and follow it. Describe the final change, the
verification performed, and remaining limitations.

Include the following visible line in the PR body, after the repository's template
content when a template exists:

```text
Briquettes-Work-Item: <work-item-id>
```

Use the exact work-item ID returned by Runner at creation or in the current
work-item record. Replace the placeholder with that value; do not infer it from
branch names or expert request IDs. When reusing a PR, ensure this line is present
for the current work item without duplicating an existing identical line or
removing other work-item references. Preserve the rest of the PR body. Include
the work-item ID in branch-only handoffs as well.

If creation times out or returns an uncertain outcome, look for the matching PR
before making another creation attempt. Confirm its reference before telling the
user that publication succeeded.

## Hand off and await merge

Return the PR URL, or the published branch for branch-only delivery, together with
verification evidence. Keep the work item open after handoff, including branch-only
delivery, so CI failures and requested revisions can continue in the same session.

When a merge notification or user follow-up arrives, confirm that the delivered
change has merged through the GitHub tools or the user's explicit confirmation.
Then complete the work item with a summary and the merged change reference.
An approved PR, passing checks, or a ready-to-merge handoff is not a merge.
Wait for the follow-up rather than polling or keeping the turn running. Leave
merging to the user.

If required PR delivery fails, leave the item open and explain the outstanding
action and who owns it. Report blocked work and unverified claims accurately.

<!-- Workflow guidance adapted from warpdotdev/warp-factory-examples at
d7bb88cfebdc35f42f829f2068d299b915f6495b. Copyright (C) 2026 Denver
Technologies, Inc. Distributed under the MIT License; see LICENSE.warp. -->
