# Briquettes Helm distribution

## Goal

Ship the current application as one coherent Helm chart, consumed through Flux.
Start with one installation. Keep the implementation and documentation small.
Implemented on `feat/helm-distribution` and verified locally. Publication and
the first Flux installation follow branch integration.

## Approach

Bundle Briquettes and its dedicated agent resources. A Briquettes-only chart would leave
operators assembling the team themselves; a platform umbrella chart would add
unnecessary infrastructure work. Keep kagent, Substrate, Temporal, their CRDs,
and their persistence externally managed.

## Application team

Keep foreman, spec, implement, and review. Fully remove triage and researcher
from role definitions, MCP tools, configuration, prompts, tests, and current
reference documentation. No disabled roles, compatibility paths, or migration
scaffolding. Preserve the remaining team's behavior and existing harness choices.

## Chart

Create `charts/briquettes/` containing:

- Briquettes Deployment, Service, configuration ConfigMap, and optional Ingress.
- The four agents, their templates, harnesses, prompts, and required tool bindings.
- Briquettes and GitHub MCP registrations and necessary application egress resources.
- Model configurations generated from provider connections and per-agent model
  selections.
- One dedicated worker pool, its service account, and one sandbox template.

Use `briquettes` as the documented Kubernetes namespace and default Temporal
namespace. Use the Helm release namespace in templates so it remains configurable.
Keep canonical prompts in `config/agents/`; package them and their license through
one deterministic preparation step, checked in CI.

## Installation choices

Use straightforward chart values for repositories, provider endpoints and Secret
references, models per agent, one GitHub token Secret reference, Briquettes/service
endpoints, resources, pool settings, sandbox image, snapshot location, Git
identity, and installation egress-policy references. Allow prompt overrides.
Generate internal resource bindings rather than making the operator repeat them.
Do not embed a particular operator's gateway, domains, audiences, or storage paths.

Start with the currently supported OpenAI-compatible provider configuration,
including direct API-key and gateway actor-JWT authentication. Respect the pinned
Codex harness's Responses API and model-option restrictions. Do not build a new
provider abstraction or promise arbitrary provider/harness combinations.

GitHub MCP credentials do not automatically authenticate sandbox Git operations.
For this first chart, private Git uses an existing authenticated proxy and its
egress configuration. Keep this limitation explicit; do not build new Git-auth
machinery. The same underlying token may be used by that external proxy.

## Release and first installation

Publish the chart to `oci://ghcr.io/ember-workbench/charts/briquettes`, alongside
`ghcr.io/ember-workbench/briquettes` images. The chart, appVersion, and default
image tag use the same release number and source revision. Publish the chart
after the matching image succeeds.

The first installation uses Flux: an OCI source, HelmRelease, and installation
values. The agent will prepare and carry out that installation when the chart is
ready, following the deployment repository's access instructions. Do not cover
other installation methods or modify shared platform infrastructure as part of
chart packaging.

## Keep it simple

Plan three reviewable deliverables: remove retired roles, package the chart, and
connect release publication plus the Flux installation configuration. Use ordinary
Helm templates and existing test tools. No multiple factories, optional platform
subcharts, existing-pool ownership mode, generic MCP extension framework,
automatic adoption, or unrelated refactors.

Documentation is limited to commented values, a short chart README with
prerequisites and the Flux configuration, and corrections to existing role/tool
references. No migration guides, alternate installation guides, onboarding suite,
or broad documentation expansion.

## Verification

Run the normal Go checks for role removal. Lint, render, and package the chart
locally; verify generated Briquettes configuration, resource references, required
tools, prompt fidelity, and matching release metadata. Cover the supported
API-key and gateway configurations and useful overrides, without a speculative
edge-case matrix. Local checks do not establish live model, Git, or MCP behavior;
verify those during the initial Flux installation.
