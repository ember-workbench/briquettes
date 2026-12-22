# Retain sandbox template identity

Users assign a sandbox template to each repository in the Workspace. Retain its
resource UID on new work items to keep their assignments through repository
configuration changes. A template with the same name can have a different image,
tools, or network grants.

Check the retained UID against the catalogue before sandbox creation. kagent
accepts a template name and cannot validate the UID in the creation request.
Briquettes accepts the risk of a replacement between catalogue observation and
creation until kagent supports UID validation.
