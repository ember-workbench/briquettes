# Agent skills

The [agent folders](agents/) are the source of truth for skill selection.
Each entry is a relative symlink to a canonical skill directory under `skills/`.
Add or remove links to change an agent's skills.

A canonical skill contains `SKILL.md` and its supporting files. The symlink name
must match the skill's frontmatter `name`; keep link targets within `skills/`.
Keep applicable licenses with the source files.

Vendored snapshots and their upstream revisions are recorded in
[the sources list](SOURCES.md).

The [chart template](../charts/briquettes/templates/agent-templates.yaml)
reads a compact index of names derived from those links by
[chart preparation](../scripts/prepare-chart.sh). CI and the chart checks run this
automatically. The index is ignored by Git and is never maintained by hand.
For direct local Helm commands, first run `bash scripts/prepare-chart.sh`.

Only that index is bundled in the chart. The
[skills Dockerfile](../Dockerfile.skills) copies canonical directories and relative
agent links together into the OCI image, which delivers the full skill contents.

Run `scripts/ci-helm.sh` after changing selections. Tests verify discovery, link
validity, metadata, binding limits, and packaged contents against the folders.
They do not prescribe which skills an agent must receive.

Skills and their supporting files are loaded in the agent runtime, separately
from the shared coding sandbox. Agent responsibilities and skill-loading behavior
live in the [agent prompts](../charts/briquettes/files/agents/).
