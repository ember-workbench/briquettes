# Warp Factories research

Reference material for designing Briquettes's dedicated agent identities,
tool access, and work-item coordination. The files under `upstream/` are an
unmodified research snapshot, not active agent instructions or deployed
configuration. Our observations and proposals belong outside that directory.

## Source and provenance

Source: [warpdotdev/warp-factory-examples](https://github.com/warpdotdev/warp-factory-examples).
Snapshot revision: [`d7bb88cfebdc35f42f829f2068d299b915f6495b`](https://github.com/warpdotdev/warp-factory-examples/tree/d7bb88cfebdc35f42f829f2068d299b915f6495b).
The [snapshot manifest](snapshot.json) records retrieval time, upstream paths,
pinned source links, and SHA-256 digests for every copied file.

The [upstream example README](upstream/examples/00-warp-default-agents/README.md)
describes these as the five default agents seeded as of August 20, 2026. This is
a snapshot of the public examples at the revision above, not a claim about the
current prompts running inside Warp's service.

## Agent identities and prompts

Each `agent.md` includes the upstream description, role type, model selection,
full prompt, and referenced integration skills.

| Upstream role | Local source |
| --- | --- |
| Foreman | [agent.md](upstream/examples/00-warp-default-agents/agents/foreman/agent.md) |
| Triage | [agent.md](upstream/examples/00-warp-default-agents/agents/triage/agent.md) |
| Specification | [agent.md](upstream/examples/00-warp-default-agents/agents/spec/agent.md) |
| Implementation | [agent.md](upstream/examples/00-warp-default-agents/agents/implement/agent.md) |
| Review | [agent.md](upstream/examples/00-warp-default-agents/agents/review/agent.md) |

The complete example also includes its [factory definition](upstream/examples/00-warp-default-agents/factory.yaml)
and [briquettes definition](upstream/examples/00-warp-default-agents/runners/linux-standard.yaml).
The [repository README](upstream/README.md) explains the other public examples.

## Reading and reuse

Read [our research notes](notes.md) for observations, limits of the available
evidence, and candidate adaptations. Tool permissions must be designed for
Briquettes; a role description does not establish which calls a deployed
agent is authorized to make.

The upstream README explicitly excludes the contents of referenced integration
skills, default scorers, and default automations from this example. Those are
not silently supplied by copying these prompts. External links in the snapshot
remain upstream links; this is not a complete offline mirror of Warp's docs.

The upstream repository is MIT licensed. Its full [license and copyright
notice](upstream/LICENSE) are retained. Keep the applicable notice with copied
or substantially adapted material when seeding our own prompts. Retain these
upstream files as reference; author Briquettes-specific identities and
tool contracts separately.

To refresh the snapshot, retrieve a specific upstream revision, replace the
copied files without editing their contents, regenerate `snapshot.json`, verify
the digests and byte equality against that revision, and update this index.
Record changes to our interpretations separately in `notes.md`.
