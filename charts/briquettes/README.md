# Briquettes chart

Packages Briquettes, its foreman and four experts, their prompts and MCP bindings,
model configurations, named agent/sandbox worker pools, and a sandbox template.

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
`briquettes.replicas` and `workerPools.<name>.replicas` accept zero for maintenance.

Platform uses the default kagent ADK harness. Its named model uses native Ollama,
and the chart's provider egress policy supplies the gateway Actor JWT. Select the
main model with `agents.platform.model` and the summarizer with
`agents.platform.compaction.model`. Compaction defaults to four invocations with
one overlap, or 108,000 prompt tokens with 24 events retained.

Set `agents.platform.tools.kubernetes.url` to the read-only kagent tool server
with Secret access disabled, and `agents.platform.tools.grafana.url` to the
existing Grafana MCP endpoint. The chart registers those services in its release
namespace and exposes an explicit tool list. When Ollama, the summarizer, and
Grafana share a gateway origin, use matching Actor JWT audiences for that origin.
The [Flux example](../../examples/flux/briquettes.yaml) configures
GLM-5.3-Flash with GPT-6-Luna summaries.

Helm release reads use the tool server's Kubernetes permissions. With Secret
access disabled, release records stored in Kubernetes Secrets are outside those
permissions. For Flux-managed releases, Platform can inspect the `HelmRelease`
status and events through the Kubernetes tools.

The GitHub Secret holds both the MCP token (`github.credentials.key`) and a complete
Git Authorization header (`github.gitAuthorizationKey`): `Basic ` followed by
base64 of `username:token`, using the same token. Provision both keys before
switching private repositories to GitHub HTTPS URLs. The token needs repository
contents read access to clone and write access to push, as well as PR permissions.
Do not put credentials in values. The sandbox sends a GitHub-scoped placeholder
header for clone, fetch, and push; the egress gateway replaces it with the Secret
value. The real credential stays outside the sandbox. Each work item still clones
its configured branch when its sandbox starts.
GitHub App installation tokens can be issued and refreshed by External Secrets
Operator into these same Secret keys. Keep the App private key with the issuer;
Briquettes does not need the App ID or a private-key mount. For Git, derive the Basic
Authorization value from `x-access-token:<installation-token>`; MCP uses the raw
installation token.
Spec and implement receive GitHub PR creation/update and read tools. Foreman
receives read tools and PR updates for marking work ready; review has no GitHub
MCP tools or GitHub egress binding. Repository edits and review use the shared
workspace, with GitHub MCP used at delivery or explicit investigation boundaries.

Select a digest-pinned `sandbox.image` with the required tools. The chart does
not select a language image or grant development download origins by default.
The [Flux example](../../examples/flux/briquettes.yaml) explicitly selects
a Go image and npm/Go/GitHub development origins. `sandbox.egressOrigins` replaces
that entire list; `[]` omits the policy and binding. Repository-origin policies
and `egressPolicyRefs.sandbox` remain additive. Development grants carry no
credentials and allow every path on each origin. The repository-origin policy
authenticates GitHub Git requests. See the [setup guide](../../README.md#run).

## Deployment configuration

`workerPools` is a map of chart-owned pools. `poolAssignments.agents` selects the
pool for all agent Harnesses; `poolAssignments.sandbox` selects the SandboxTemplate
pool. Assignments must name a defined pool. Both may select the same pool when
shared capacity is wanted. An unassigned pool is still managed by the chart.
Pool keys combine with the release name to create `<release>-<key>-pool`.
No external default pool is selected.

Each pool exposes native `replicas`, `workerImage`, `sandboxClasses`, and
`template` settings from Substrate 1.0.1. The template supports `labels`,
`annotations`, `nodeSelector`, `tolerations`, `nodeAffinity`, `priorityClassName`,
`resources`, and `serviceAccountName`. It does not support full Pod affinity or
topology-spread constraints; node eligibility does not guarantee distribution.
The chart creates each pool's ServiceAccount by default. Set
`serviceAccount.create: false` and `template.serviceAccountName` to reference an
existing account. Otherwise a supplied name names the account the chart creates.
Use `serviceAccount.labels` and `serviceAccount.annotations` for identity metadata.
Keys in `ate.dev` and its subdomains are reserved by Substrate.

Worker `resources.requests` control Kubernetes scheduling reservations;
`resources.limits` set the shared worker budget Substrate uses to admit actors.
Individual agent/sandbox CPU and memory limits are configured separately in the
external kagent installation (`config.runtimeDefaults` and `config.sandboxes`).
Runtime defaults affect all its applicable agents, not just Briquettes.
Allow worker overhead when fitting actor limits into a worker's budget. gVisor
workspace files, temporary files, and processes share the actor memory limit.
Snapshot storage remains an external prerequisite selected by `snapshotLocation`.

Briquettes's workload controls live under `briquettes`: `image`, `replicas`,
`imagePullSecrets`, `resources`, `nodeSelector`, `tolerations`, `affinity`,
`topologySpreadConstraints`, `priorityClassName`, pod/deployment labels and
annotations, `serviceAccount`, `automountServiceAccountToken`, security contexts,
probes, strategy, termination grace period, `env`, `envFrom`, `volumes`, and
`volumeMounts`. Setting an individual probe to `null` omits it. To select
`strategy.type: Recreate`, also set `strategy.rollingUpdate: null` because Helm
merges maps. Supply a Briquettes service-account name to reference an existing
account; `create: true` creates that account instead. No application RBAC is
created. Connection environment variables, selectors, config checksum, and the
`config` volume/mount remain chart-owned; extra mounts cannot cover `/app/config`.
Explicit environment entries take precedence over `envFrom` sources in Kubernetes.

`service` supports type, port, labels, annotations, node port, cluster IP,
load-balancer class/source ranges, traffic policies, and session affinity.
`ingress` supports class, host, TLS, labels and annotations. Briquettes stays at the
root path and its Service selector and named HTTP target remain chart-owned.

This replaces the former root `image`, `replicaCount`, `imagePullSecrets`,
`nodeSelector`, and `resources` values with the corresponding `briquettes` values
(`replicaCount` becomes `briquettes.replicas`). Replace `workerPool` with named
`workerPools` and explicit assignments; old keys are rejected. GitHub integration,
agent prompts and workflow skills remain chart-owned.

Publish the updated chart before changing a consumer's values. Coordinate pool
replacement during maintenance, as generated pool names change. Existing
sessions/sandboxes can retain old pool references; stop or finish their work
before retiring the old pool, then start fresh sessions against the new bindings.
See [storage and recovery](../../docs/operations/storage-and-recovery.md#worker-pool-reconfiguration).

Charts publish to `oci://ghcr.io/ember-workbench/charts/briquettes` after the
matching image succeeds. Chart version, appVersion, and default image tag share
one release number. Leave `briquettes.image.tag` empty to keep them aligned.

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
`briquettes.imagePullSecrets` does not configure worker image pulls. New agent
sessions pick up changed skill bindings; existing sessions keep their revision.


The release image includes the React workspace at the Briquettes HTTP origin. The
chart’s root ingress also serves its assets and `/api` routes; no separate UI
service is needed. Its Briquettes configuration selects the release’s foreman for
conversation discovery and creation. Browser operations use Briquettes’s APIs;
provider sessions and A2A traffic stay server-side. Preserve SSE streaming through
your ingress (avoid response buffering or a timeout shorter than five minutes).
