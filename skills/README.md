# Agent skills

`Dockerfile.skills` packages this directory into the `briquettes-skills`
OCI image. The chart selects skills for each agent from that image through
`skills.image`, pinned by digest. There are no per-agent skill settings.

Authored Briquettes skills live under `briquettes/`, grouped by the
agent that owns their procedure. Shared procedures live under `shared/`. Folder
placement organizes the source; chart bindings determine which skills each agent
receives.

| Agent | Skill | Image path |
| --- | --- | --- |
| Foreman | `coordinate-change` | `briquettes/foreman/coordinate-change` |
| Spec, Implement | `manage-pull-request` | `briquettes/shared/manage-pull-request` |
| Spec | `develop-specification` | `briquettes/spec/develop-specification` |
| Review | `review-change` | `briquettes/review/review-change` |
| Implement | `implement-change` | `briquettes/implement/implement-change` |
| Implement | `ponytail` | `ponytail` |

Spec and implement use the shared PR skill for creating/updating the work item's
single draft PR, keeping metadata current and reporting delivery to foreman.
Foreman owns readiness and completion. Repository/user instructions determine
artifact versioning and non-PR delivery; findings without a repository artifact
convention or explicit document request stay in expert responses. Repository work
and review stay in the shared workspace; PR reads are not a progress loop.

Each agent selects and reads its workflow from the runtime's skill catalog. Core
prompts do not enumerate skill names or paths. The foreman uses kagent's skill
tools; the experts use the Codex runtime's skill discovery and loading mechanism.

Release charts supply the matching image digest. Source charts leave the image
empty and omit skill bindings; configure a published digest-pinned image before
running the canonical agents, which depend on these workflows.

The authored workflows are adapted from the existing agent prompts, whose role
structure derives from `warpdotdev/warp-factory-examples` at revision
`d7bb88cfebdc35f42f829f2068d299b915f6495b`. Each skill retains attribution and a
local `LICENSE.warp` so the notice accompanies the individually selected skill.

`ponytail/SKILL.md` is copied unchanged from
[DietrichGebert/ponytail](https://github.com/DietrichGebert/ponytail/tree/ebd8654c2c627f721eb8f9c0d1bd4090a29f9e10/skills/ponytail)
at revision `ebd8654c2c627f721eb8f9c0d1bd4090a29f9e10`, under the included
MIT license. Only the standalone skill is bundled; plugin hooks are not needed.

Skills run in the agent runtime. Their supporting files are not automatically
available in Runner's shared coding sandbox. Ponytail requires no scripts.
