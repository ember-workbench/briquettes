# Share the operator workspace under installation authority

Admit active, direct members of a configured GitHub organization team through the
organization-owned GitHub App. Operators share the deployment's conversations
and work items so team members can pick up or stop each other's work. Briquettes
attributes workspace actions to the operator, while agents use the App
installation's repository grants so work can proceed independently of an
individual operator's GitHub access.

## Consequences

Every admitted operator can direct work against the repositories registered in
the deployment. Operators can view and cancel each other's work items.
Repository operations authenticate to GitHub as the App installation, and Briquettes
records the operator who initiated the workspace action.
