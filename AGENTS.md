# Agent instructions

Read [CONTRIBUTING.md](CONTRIBUTING.md) before you change or review code.
It defines the project stage, engineering rules, and verification commands.

## Documentation

Use ASD-STE100 for docs, site content, and messages. Follow the
[documentation rules](CONTRIBUTING.md#documentation) and [glossary](GLOSSARY.md).

- Use [README.md](README.md) for initial setup.
- Use [How Briquettes works](docs/how-it-works.md) for system boundaries.
- Use [Work item and tool contracts](docs/workflow-contract.md) for Briquettes behavior.
- Use [Response notifications and sandbox outcomes](docs/events.md) for notices and streams.
- Use [Storage and recovery](docs/operations.md) for operations.
- Use [OpenAPI](api/openapi.yaml) and the [MCP definitions](internal/mcpserver/) for exact interfaces.
- Put agent procedures in their prompts or skills.

## Agent skills

Follow the [Skillsaw setup](CONTRIBUTING.md#skillsaw-setup) in a fresh checkout.

<!-- skillsaw:start -->
## skillsaw skills

This repo uses the skillsaw skills. Each skill is a folder with a `SKILL.md` file.

- Skills: `.agents/skills/<name>/SKILL.md`. Read the file of a skill before you do its task.
- Rules: `.agents/rules/*.md`. Obey each rule in all work.
- Procedures: `.agents/procedures/*.md`. Read one only when a skill names it.
- Each skill starts with an interview. Ask only the questions that the repo does not answer.
- After an install, do the `.agents/skills/configure/SKILL.md` skill one time: it sets the
  livery, the folders and the issue tracker of the repo.
<!-- skillsaw:end -->

Keep Skillsaw pages in the repository for local preview. Use PRD work items to track work.