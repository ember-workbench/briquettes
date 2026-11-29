# Agent skills

`Dockerfile.skills` packages this directory into the `briquettes-skills`
OCI image. The chart binds `ponytail` to the implementer through
`skills.image`, pinned by digest. There are no per-agent skill settings.

`ponytail/SKILL.md` is copied unchanged from
[DietrichGebert/ponytail](https://github.com/DietrichGebert/ponytail/tree/ebd8654c2c627f721eb8f9c0d1bd4090a29f9e10/skills/ponytail)
at revision `ebd8654c2c627f721eb8f9c0d1bd4090a29f9e10`, under the included
MIT license. Only the standalone skill is bundled; plugin hooks are not needed.

Skills run in the agent runtime. Their supporting files are not automatically
available in Runner's shared coding sandbox. Ponytail requires no scripts.
