# Agent instructions

Follow [CONTRIBUTING.md](CONTRIBUTING.md) for engineering rules and verification.
Read the applicable sections before you make or review changes.

## Documentation

Write the docs, the site and the messages in ASD-STE100 (Simplified Technical
English).

- Use approved words and meanings from ASD-STE100. Use necessary technical names
  and technical verbs. Use the terms in [GLOSSARY.md](GLOSSARY.md) consistently.
- Use short sentences and the active voice. Give one instruction per sentence.
  Use a maximum of 20 words per procedural sentence and 25 words per descriptive
  sentence. Keep code, commands, names, and protocol values exact.
- Write for the reader's task. Use numbered steps for procedures. Give the
  necessary conditions before the steps. Put results after the steps.

### One source for each fact

Before you edit the docs, find the source that owns the information. Update
that source. Use links to it from other guides when the reader needs it.
Use the following document responsibilities.

| Source | Responsibility |
| --- | --- |
| `README.md` | Product introduction and initial setup. |
| `docs/how-it-works.md` | Architecture, component responsibilities, and system boundaries. |
| `docs/workflow-contract.md` | Work item behavior and agent and client contracts. |
| `docs/events.md` | Notification delivery and event streams. |
| `CONTRIBUTING.md` | Engineering rules, build, test, and contribution procedures. |
| `GLOSSARY.md` | Domain terms and their meanings. |
| Chart and skills guides | Configuration and packaging instructions for their respective components. |
| OpenAPI, tool schemas, and tool descriptions | Exact interface definitions and tool arguments. |
| Agent prompts and skills | Agent responsibilities and work procedures. |

- Document a new feature in the source that owns it. Do not add a feature
  inventory to each guide. Include a link only where it helps the reader.
- Keep instructions for agents that run in Briquettes in their prompts and
  skills. Do not copy their responsibilities, procedures, or tool instructions
  into the project docs. Describe what Briquettes enforces in its contracts.
- Give each detail, such as a limit, status list, or tool signature, one home.
  A guide can explain how that detail affects its reader and link to the source.
- Update other guides only if their reader's steps or system boundaries change.
  Remove incorrect statements and repeated descriptions when you change a feature.
- Describe current behavior. Keep implementation plans, progress reports, old
  decisions, test evidence, and release history in their designated records.
  Do not copy them into the current guides or site. Do not update historical
  records as part of routine documentation maintenance.
- Keep migration details for a specific change with its change record. Include
  only procedures that operators need for current installation, upgrades, or
  recovery in the operations guide. Remove obsolete rollout instructions from
  the current guides.
- Keep each guide as short as possible. Remove details that the reader does not
  need for the guide's purpose. Do not document each test case, internal code
  decision, or step in a completed ticket.
- Use relative links to this repository. Check links, commands, and statements
  against the current implementation before you finish.

### Privacy and repository scope

- Do not include personal information or sensitive data in docs, site content,
  examples, diagrams, or screenshots.
- Exclude credentials, tokens, private URLs, email addresses, account IDs, and
  deployment-specific identifiers.
- Use synthetic values and placeholders. Use reserved example domains for sample
  URLs. Remove sensitive data from copied logs and command output.
- Document Briquettes. Do not name, link to, or depend on other repositories,
  their files, their instructions, or their deployments in project documentation.
  Use public product and protocol names when necessary to describe integrations.

## Agent skills

Follow the [Skillsaw setup](CONTRIBUTING.md#skillsaw-setup) in a fresh checkout.

<!-- skillsaw:start -->
## skillsaw skills

This repo uses the skillsaw skills. Each skill is a folder with a `SKILL.md` file.

- Skills: `.agents/skills/<name>/SKILL.md`. Read the file of a skill before you do its task.
- Rules: `.agents/rules/*.md`. Obey each rule in all work.
- Each skill starts with an interview. Ask only the questions that the repo does not answer.
- After an install, do the `.agents/skills/configure/SKILL.md` skill one time: it sets the
  livery, the folders and the issue tracker of the repo.
<!-- skillsaw:end -->

Keep Skillsaw pages in the repository for local preview. Use PRD work items to
track work.
