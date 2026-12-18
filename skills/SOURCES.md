# Vendored skill sources

The following skills were copied from the global installation in
`~/.agents/skills` on 2026-12-04, including their supporting files. The installed
copies are the source for this snapshot; they may contain local changes from the
upstream revisions recorded by the installer. Updating a global installation does
not update this image. Re-vendor deliberately and run `scripts/ci-helm.sh`.

| Skill | Upstream collection | Installer revision |
| --- | --- | --- |
| [frontend-design](anthropic/frontend-design/SKILL.md) | [anthropics/skills](https://github.com/anthropics/skills) | `c82f95bc9d46711013adb11f692bcd915f559ce0` |
| [documentation-writer](github-awesome-copilot/documentation-writer/SKILL.md) | [github/awesome-copilot](https://github.com/github/awesome-copilot) | `43a11657b19afaa96568f4736a14f80583b8f583` |
| [helm-chart-scaffolding](wshobson-agents/helm-chart-scaffolding/SKILL.md) | [wshobson/agents](https://github.com/wshobson/agents) | `e66c24f24d475dff3d34cc3042038b4003ced44e` |
| [vercel-composition-patterns](vercel-agent-skills/vercel-composition-patterns/SKILL.md) | [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) | `5a37a6329fbad3666c3207392a6a7c0110e92efb` |
| [vercel-react-best-practices](vercel-agent-skills/vercel-react-best-practices/SKILL.md) | [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) | `5a37a6329fbad3666c3207392a6a7c0110e92efb` |
| [web-design-guidelines](vercel-agent-skills/web-design-guidelines/SKILL.md) | [vercel-labs/agent-skills](https://github.com/vercel-labs/agent-skills) | `5a37a6329fbad3666c3207392a6a7c0110e92efb` |

The Anthropic skill includes its own `LICENSE.txt`. The GitHub and wshobson
skills include the upstream repository license alongside each skill. Vercel
declares the agent-skills collection MIT in its upstream README; the React skills
also retain their MIT frontmatter declarations. Upstream provides no standalone
license file in that collection at the recorded revision.

`web-design-guidelines` includes a local offline adaptation: its instructions
load `references/command.md` instead of fetching live rules. The skill records
the guidelines source revision and SHA-256; preserve both with the snapshot.

## Pocock collection

The selected skills under `mattpocock/` were copied with supporting files from
`~/.codex/plugins/cache/mattpocock/mattpocock-skills/1.3.2`.
The installer records [mattpocock/skills](https://github.com/mattpocock/skills)
revision `58af1d77d729302e277e034758973e42561a63f8`.
Each selected skill includes the collection's MIT license. The PR composition
skill also preserves its upstream attribution in `CREDITS.md`.

Agent selection is expressed only by the relative links in `skills/agents/`.
The initial import preserves all upstream instructions and invocation metadata;
The follow-up commit enables autonomous workflow discovery and replaces two
cross-role workflow calls with generic handoffs. Shared guidance and supporting
files remain unchanged; role names, routing, and execution tools stay in the
agent prompts.

## Grafana collection

[promql](grafana-skills/promql/SKILL.md) is vendored from
[grafana/skills](https://github.com/grafana/skills/tree/8fb72a527961f05e708f53d2a0500709e12d7970/skills/grafana-core/promql)
at revision `8fb72a527961f05e708f53d2a0500709e12d7970`. The copy includes the
upstream reference file and Apache-2.0 license.

## Mise

[mise](jdx/mise/SKILL.md) and its supporting documentation were extracted from
`/mise/builtin-skills/mise` in the tested Briquettes mise sandbox image,
`ghcr.io/example-org/project-21@sha256:96a7af846b1aac4ce02a6ce71241221ae2ab0d2c7ac9556478850692addadd63`.
The bundled skill matches [mise v2026.12.12](https://github.com/jdx/mise/tree/v2026.12.12)
and retains its `.mise-version` manifest. The accompanying MIT license is from
that upstream release. Spec, Implement, and Review receive the skill because
they can execute commands and write files in the shared sandbox.

## Shared Go metadata

The cc-skills-golang instructions and supporting files are preserved. Their
frontmatter omits the upstream user-invocable and paths extensions and nested
metadata.openclaw block: the foreman's Google ADK parser rejects those fields.
Keep supported author, version, license, compatibility, and allowed-tools metadata.
The chart tests validate every skill bound to Foreman or Platform with that
runtime's parser.
