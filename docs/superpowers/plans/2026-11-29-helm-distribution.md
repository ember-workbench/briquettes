# Helm Distribution Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Ship the existing application as a cohesive chart through GHCR and Flux, with only spec, implement, and review experts.

**Architecture:** Keep the application structure and externally managed kagent, Substrate, and Temporal. Port dedicated deployment resources into ordinary Helm templates; consumers supply installation choices through values.

**Tech Stack:** Go and the existing test libraries; Helm templates; GitHub Actions; Flux OCIRepository/HelmRelease. Pin Helm to `v4.3.0`, available locally for verification.

**Spec:** `docs/superpowers/specs/2026-11-29-helm-distribution-design.md`

## Global Constraints

- Four agents: foreman, spec, implement, review; no retained triage/researcher roles or tools.
- Keep existing harness assignments: foreman uses kagent; the three experts use Codex.
- Kubernetes installation examples and Temporal namespace default to `briquettes`; templates use `.Release.Namespace`.
- Chart owns one pool, service account, and sandbox template. External platforms and their credentials/storage grants remain prerequisites.
- Provider/MCP endpoints and authentication are consumer configuration; no installation-specific gateway assumptions.
- One GitHub Secret reference authenticates MCP; private Git uses an existing authenticated proxy, separately configured.
- Chart registry: `oci://ghcr.io/ember-workbench/charts/briquettes`; image registry: `ghcr.io/ember-workbench/briquettes`.
- Documentation: commented values, short chart README, one Flux example, necessary corrections to existing references. No other install methods or migration material.
- No new frameworks, platform subcharts, ownership modes, factory features, or unrelated refactors.

## Review Focus

- Retiring roles must preserve expert-session reuse and cross-expert isolation; exercise retained roles in the existing integration tests (Task 1).
- A release/namespace override must keep every generated internal binding valid; render an alternate release and load its Briquettes config (Task 2).
- API-key and actor-JWT settings must generate consistent model/MCP authentication without token values; render both supported paths (Task 2).
- Codex models must not inherit kagent-only reasoning options; reject unsupported generated Codex configuration (Task 2).
- Packaged prompts and the image must match the chart release; inspect prepared assets and a package with overridden release metadata (Tasks 2–3).

## Task 1: Remove retired experts

**Files:**
- Modify `internal/experts/model.go`, `internal/mcpserver/tools.go`, `config/briquettes.yaml`.
- Delete `config/agents/triage.md`, `config/agents/researcher.md`, and the four retired `internal/mcpserver/schemas/br_{send,get}_{triage,research}_{message,response}.tool-input.schema.json` files (only the actual send-message/get-response combinations).
- Update affected tests beside config, MCP, coordination, server, and kagent; integration fixtures in `tests/integration`.
- Correct role/tool references in `README.md`, `docs/how-it-works.md`, `docs/workflow-contract.md`, `docs/development.md`. Leave historical records alone.

**Interfaces:** Consumes existing role registration and configuration loading. Produces `experts.Roles() == []experts.Role{experts.Spec, experts.Implement, experts.Review}`, three required config bindings, and six expert messaging tools.

- [x] Change `TestLoadRequiresEveryExpertBinding` to accept exactly spec/implement/review; add cases rejecting appended `triage` and `researcher` entries. Change MCP discovery's literal expected list to omit all four retired tools. Run focused tests and confirm failure before changing production code.
- [x] Remove production role constants, tool registrations, retired schemas, config entries, and prompts. Convert fixtures using triage/researcher to distinct retained roles, preserving the assertions rather than deleting their behavioral coverage.
- [x] Run `go test ./internal/config ./internal/mcpserver ./internal/coordination ./internal/kagent ./internal/server ./tests/integration`, then `scripts/ci-go.sh`. Expect all default checks to pass; live smoke remains opt-in.
- [x] Correct current documentation references and commit this focused change as `refactor(experts): remove triage and researcher roles`.

## Task 2: Package the current application

**Files:**
- Create `charts/briquettes/Chart.yaml`, `.helmignore`, `values.yaml`, `values.schema.json`.
- Create `templates/_helpers.tpl`, `briquettes.yaml`, `agents.yaml`, `models.yaml`, `mcp.yaml`, `egress.yaml`, `workerpool.yaml`, `sandbox.yaml` inside that chart. Each owns the named responsibility; keep helpers limited to naming/reused content.
- Create `scripts/prepare-chart.sh` and generated chart `files/agents/` assets, including `LICENSE.warp`.
- Create `charts/contract_test.go`, `charts/testdata/direct.yaml`, `charts/testdata/gateway.yaml`, and `scripts/ci-helm.sh`.

**Interfaces:** Produces a standalone chart. `prepare-chart.sh` copies the four canonical prompts/license; `prepare-chart.sh --check` checks equality without modifying files. `ci-helm.sh` runs asset checks, linting, rendering contract tests, and packaging locally.

**Values contract:**
- `image.{repository,tag}`, `replicaCount`, `resources`, `nodeSelector`, `imagePullSecrets`, `service.port`, `ingress.{enabled,className,host,tls,annotations}`.
- `kagent.url`, `briquettes.origin`, `temporal.{address,namespace}`; namespace defaults to `briquettes`. Origin is reachable by kagent and supplies callback/MCP addresses.
- `repositories.<name>.url`; generate sandbox/expert bindings in Briquettes's mounted configuration.
- `providers.<name>.{baseURL,credentials,actorJwt}`: credentials references `{existingSecret,key}`; actorJwt supplies `{audiences}`. Exactly one auth form. Generated providers are OpenAI-compatible.
- `models.<name>.{provider,model,openAI}`; provider connection supplies endpoint/auth, while `openAI` holds supported model options. `agents.<role>.{model,prompt}` selects a model and optionally replaces its canonical prompt.
- `github.{endpoint,credentials}`: one `{existingSecret,key}` reference. Bundle the current GitHub PR/Actions tool names.
- `workerPool.{replicas,image,sandboxClass,configRef}`, `sandbox.{image,gitAuthorName,gitAuthorEmail,env}`, `snapshotLocation`, and `egressPolicyRefs.{agents,sandbox}` for existing installation policies.
- Preserve current operational defaults where portable; require environment-specific inputs. Do not render Secrets or evaluate values with `tpl`. Use the current pinned kagent resource fields and credential mechanisms.

- [x] Write chart contract tests first. With `HELM_BIN=helm`, render each complete fixture and assert: four Agents, three expert bindings accepted by `config.Load`, matching local references, separate Briquettes/pool names, required MCP allowlists, exact canonical prompts, and credential references without secret values. Confirm failure while the chart is absent. Tests skip Helm invocation unless `HELM_BIN` is explicitly set; `ci-helm.sh` always sets it and fails if unavailable.
- [x] Port the existing working resource shapes. Generate names from the release; generate references from the same helpers. Add a config checksum to the Briquettes pod template. Keep foreman compaction configurable through `agents.foreman.compaction` and resolve its summarizer through the named models.
- [x] Add the small schema and necessary reference checks: required repositories/endpoints/model selections, unknown model/provider references, exclusive auth, digest-pinned sandbox image, and Codex Responses/options restrictions. Add negative contract cases for missing required input and incompatible Codex options.
- [x] Run `scripts/ci-helm.sh` against direct API-key and neutral actor-JWT gateway fixtures. Render one alternate release/namespace with prompt/model overrides. Inspect the package for prompts/license and ensure no platform controllers or CRDs are bundled. Do not claim this establishes live runtime readiness.
- [x] Commit as `feat(helm): package briquettes and its agent team`.

## Task 3: Publish matching releases and prepare Flux consumption

**Files:** Modify `.github/workflows/ci.yml`; create `charts/briquettes/README.md` and `examples/flux/briquettes.yaml`; make only necessary ownership/reference corrections in existing guides.

**Interfaces:** Consumes `scripts/ci-helm.sh`, prepared chart assets, and the existing release job's `version`/`image_version`. Produces a GHCR OCI chart matching the successful image and one Flux example referencing it.

- [x] Add chart checks to CI, installing the pinned Helm version. Use the same source revision already selected by the workflow; leave existing Go checks intact.
- [x] Add a chart publication job dependent on successful checks, release metadata, and image publication. Prepare assets, package with `--version` and `--app-version` set to `image_version`, and push to `oci://ghcr.io/ember-workbench/charts`. Default image tag comes from `.Chart.AppVersion`, with an explicit override only when supplied.
- [x] Verify locally by packaging with version/appVersion `0.999.0` and asserting the packaged metadata and default rendered image tag are all `0.999.0`. Check workflow dependencies and shell syntax; actual publication is verified by CI after integration.
- [x] Provide one Flux `OCIRepository` and `HelmRelease` using `chartRef`, namespace `briquettes`, a pinned chart version, and neutral installation values. Keep the README short: prerequisites, required configuration, this Flux example, and the private-Git limitation. Do not add other installation guides.
- [x] Run `scripts/ci-helm.sh`, `scripts/ci-go.sh`, and `git diff --check` after final changes. Review the branch against the approved scope, then commit as `ci(helm): publish matching charts for Flux`.
- [ ] After the chart is reviewable and published, prepare the actual Flux configuration in the deployment repository using its instructions. Initial rollout and live verification follow there; they do not expand chart packaging into shared-platform provisioning.
