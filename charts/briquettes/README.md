# Briquettes chart

Packages Briquettes, foreman/spec/implement/review, their prompts and MCP bindings,
model configurations, a dedicated worker pool, and a sandbox template.

Requires existing kagent and Substrate installations compatible with the versions
in [Chart.yaml](Chart.yaml), an existing Temporal namespace, snapshot storage,
and the namespace-local Secrets referenced in values. Configure kagent to watch
the release namespace and Substrate to serve it and access its credentials/storage.
Worker namespace permissions must allow the configured Substrate worker runtime.

Use the [Flux example](../../examples/flux/briquettes.yaml) in your configuration
repository. Create the `briquettes` Kubernetes namespace through your existing
namespace management. Set the OCI source tag to a published release, and replace
the example repositories, model IDs, endpoints, and Secret references. Enable and
configure Ingress in values when needed for your Briquettes origin. Use a trusted
network or access-controlled ingress: operator REST APIs are unauthenticated and MCP
caller identity is not cryptographically verified by Briquettes.

[Commented values](values.yaml) describe the supported settings. Define provider
connections once and choose a named model for each agent. Providers support
API-key Secret references or gateway actor-JWT audiences. The three Codex experts
require the Responses API and do not support `openAI.reasoningEffort`; the foreman
can use that option. Prompts can be replaced per agent. Foreman compaction uses
the bundled handoff prompt; `agents.foreman.compaction.prompt` overrides it.
`replicaCount` and `workerPool.replicas` accept zero for maintenance.

The GitHub Secret holds both the MCP token (`github.credentials.key`) and a complete
Git Authorization header (`github.gitAuthorizationKey`): `Basic ` followed by
base64 of `username:token`, using the same token. Provision both keys before
switching private repositories to GitHub HTTPS URLs. The token needs repository
contents read access to clone and write access to push, as well as PR permissions.
Do not put credentials in values. The sandbox sends a GitHub-scoped placeholder
header for clone, fetch, and push; the egress gateway replaces it with the Secret
value. The real credential stays outside the sandbox. Each work item still clones
its configured branch when its sandbox starts.
Spec and implement receive GitHub PR creation/update and read tools. Foreman
receives read tools and PR updates for marking work ready; review has no GitHub
MCP tools or GitHub egress binding. Repository edits and review use the shared
workspace, with GitHub MCP used at delivery or explicit investigation boundaries.

The default Go sandbox attaches a development egress policy for public npm,
Go modules/checksums and storage redirects, and GitHub source/API/release downloads.
`sandbox.egressOrigins` in [values.yaml](values.yaml) lists the nine HTTPS origins.
Overrides replace the entire list; `[]` omits that policy and its sandbox binding.
Repository-origin policies and `egressPolicyRefs.sandbox` remain additive. These
development grants carry no credentials and allow every path on each origin.
The repository-origin policy authenticates GitHub Git requests. See the
[setup guide](../../README.md#run) for download and image boundaries.

Charts publish to `oci://ghcr.io/ember-workbench/charts/briquettes` after the
matching image succeeds. Chart version, appVersion, and default image tag share
one release number. Leave `image.tag` empty to keep them aligned.

Release charts also pin `skills.image` to the matching
`ghcr.io/example-org/project-22` image digest. Per-agent folders in
[`skills/agents`](../../skills/agents) select skills through relative symlinks;
packaging derives a compact index of names from those folders. See the
[skills guide](../../skills/README.md) to add or remove selections without editing
templates. Full skill contents are delivered only through the OCI image. Source charts
leave `skills.image` empty and omit skill bindings. Set it to a published
`repository@sha256:digest` before running the canonical agents, which depend on
these workflow skills.
To pull through an internal proxy without pinning an old release digest, set only
`skills.registry` to its hostname and optional port, for example:

```yaml
skills:
  registry: service-16.example.invalid:5000
```

The chart replaces the registry in `skills.image` and retains its repository path
and digest. Chart upgrades therefore keep selecting the matching skills version.
The proxy must serve that same path and digest. Leave `skills.registry` empty to
use the registry in `skills.image`; an empty `skills.image` still omits skills.

For direct anonymous pulls from GHCR, make the `briquettes-skills` package
public through its package settings after CI first publishes it.
This permits pulls without configuring Substrate registry credentials;
the Briquettes image, repository, and chart package retain their own visibility.
Substrate workers need registry access and credentials for private images;
Briquettes's `imagePullSecrets` do not configure worker image pulls. New agent
sessions pick up changed skill bindings; existing sessions keep their revision.


The release image includes the React workspace at the Briquettes HTTP origin. The
chart’s root ingress also serves its assets and `/api` routes; no separate UI
service is needed. Its Briquettes configuration selects the release’s foreman for
conversation discovery and creation. Browser operations use Briquettes’s APIs;
provider sessions and A2A traffic stay server-side. Preserve SSE streaming through
your ingress (avoid response buffering or a timeout shorter than five minutes).
