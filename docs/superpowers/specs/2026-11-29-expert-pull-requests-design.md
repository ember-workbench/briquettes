# Expert pull request delivery

Status: approved for implementation by the user conversation.

Spec and implement own creating and updating the work item's pull request and
reporting delivery to foreman. Foreman owns coordination, user checkpoints,
review routing, and completion. Review receives no GitHub MCP access.

The shared workspace and Git branch remain the source for repository work and
review. GitHub MCP is used at delivery boundaries, for explicit feedback/CI
investigation, or to resolve an uncertain operation, not for progress polling.

Follow applicable repository instructions for artifacts and delivery. Supporting
documents are written only when the repository defines their versioning convention
or the user requests them; otherwise findings go into the expert response.
Repository changes default to PR delivery unless repository/user instructions specify
another path. Use one work branch and at most one PR per work item: a spec draft
can open it, then implementation updates it. Draft publication does not authorize
implementation. Non-PR workflows remain supported.

Replace the foreman-only publish-change skill with shared manage-pull-request,
used by spec and implement. Retain repository templates/conventions, the exact
Briquettes-Work-Item marker, matching-PR discovery before creation, uncertain
creation recovery, and verified publication. Update agent-authored title/body as
scope evolves, preserving user content and other work-item references. Keep draft
while decisions/review are pending; foreman supplies review disposition and marks
it ready itself. Experts report repository, branch/base, commit, PR URL,
readiness, checks, and remaining decisions. Foreman passes this context onwards.

Chart bindings grant spec and implement the existing PR mutation and GitHub read
operations, foreman read operations and readiness updates, and review none.
All GitHub-enabled roles receive the authenticated egress binding; the MCP server advertises the
union of supported operations. No application API or persistence changes.

Verification covers rendered skills, tools, and egress in direct/gateway and
custom-release configurations, no reviewer access, OCI registry overrides, and
skill behavior scenarios. The observed baseline routes proposal publication via
implement and foreman and gates the draft behind review. Documentation follows
the resulting ownership and artifact conventions. No live GitHub changes or
cluster rollout are part of this implementation.
