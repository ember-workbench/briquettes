# Agent skills

The [agent folders](agents/) are the source of truth for skill selection.
Each entry is a relative symlink to a canonical skill directory under `skills/`.
Add or remove links to change an agent's skills.

A canonical skill contains `SKILL.md` and its supporting files. The symlink name
must match the skill's frontmatter `name`; keep link targets within `skills/`.
Keep applicable licenses with the source files.

The [chart template](../charts/briquettes/templates/agent-templates.yaml)
discovers selections through its `files/skills` link. Helm includes linked content
when packaging the chart. The [skills Dockerfile](../Dockerfile.skills) copies
canonical directories and relative agent links together into the OCI image.
No binding list or generation step is required.

Run `scripts/ci-helm.sh` after changing selections. Tests verify discovery, link
validity, metadata, binding limits, and packaged contents against the folders.
They do not prescribe which skills an agent must receive.

Skills and their supporting files are loaded in the agent runtime, separately
from the shared coding sandbox. Agent responsibilities and skill-loading behavior
live in the [agent prompts](../charts/briquettes/files/agents/).
