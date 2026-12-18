# Freeze team assignments on work items

When a work item is created, Briquettes retains the agent team assigned to its repository. Discovery
and delegation use the retained assignment so changes to the configured team
apply to new work items and existing work can continue with its original team.

kagent determines which tools each agent session receives. For work-item
operations, Briquettes verifies the calling agent's identity and its conversation's
relationship to the work item.
