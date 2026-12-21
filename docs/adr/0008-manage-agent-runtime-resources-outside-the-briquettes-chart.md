# Manage agent runtime resources outside the Briquettes chart

Users configure Agent teams in Briquettes from the Agent catalogue. Operators can
manage the Agent lifecycle independently with native kagent resources. Keep
Agent definitions, runtime resources, WorkerPools, and sandbox templates outside
the Briquettes chart. Keep the Briquettes MCP registration in the chart because its
endpoint and authentication settings belong to Briquettes.

Manage Agent prompts and skills with their Agent configuration. Publish skill
packages independently of Briquettes. This reduces duplicate configuration of
native resources and lets operators change Agent capabilities independently
of Briquettes releases.
