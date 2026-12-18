# Share the workspace under installation authority

Admit active, direct members of a configured GitHub organization team through the
organization-owned GitHub App. Users share the deployment's conversations
and work items so team members can pick up or stop each other's work. Briquettes
attributes workspace actions to the user, while agents use the App
installation's repository grants so work can proceed independently of an
individual user's GitHub access.

## Consequences

Every admitted user can direct work against the repositories registered in
the deployment. Users can view and cancel each other's work items.
Repository operations authenticate to GitHub as the App installation, and Briquettes
records the user who initiated the workspace action.
