# Static Factory Configuration and UI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Deliver one PR containing deployment-owned configuration and the agreed repository/run UI.

**Architecture:** Load a validated, immutable catalog at API startup and move the existing worker capability settings into the main configuration. Submission resolves repository IDs and named repository workflows and their shared templates into the existing frozen execution snapshot. The dashboard uses configured repository IDs in paths, loads existing history pages, and selects the newest run in JavaScript.

**Tech Stack:** Go, net/http, existing YAML decoder and OpenAPI generator, Temporal, existing PostgreSQL history storage, plain JavaScript modules and CSS.

**Spec:** [Static factory configuration and workflow triggering](../specs/2026-10-23-static-factory-configuration-design.md)

## Global Constraints

- One PR for configuration and UI together. No schedules, projects, repository graph/worker/policy overrides, multi-repository execution, GitHub App, controller, CRD, or history-query redesign.
- Git owns definitions. No editable database catalog or database seeding.
- Worker configuration remains portable; manifests own container deployment and private agent settings.
- Preserve existing operation, checkout, retry, recovery, snapshot, and output contracts.
- Triggering through REST needs no authentication; history intake retains authentication. Other protected endpoints retain their current policy.
- Use stable configured repository IDs in paths. No compatibility routes for old query links.
- Keep one run list on the left, output on the right, repository selection in the top navbar, and workflow selection inside the New run modal.
- Use the existing paginated history API and client sorting to select the newest run after loading its pages. Do not add a latest-run endpoint or redesign database pagination.
- Follow AGENTS.md: named constants, generated REST types, context propagation, bounded individual reads, named SQL arguments, and focused Conventional Commits.
- This plan does not authorize deploying to the homelab or accessing a connected cluster.

## Review Focus

- A configured repository with zero runs remains selectable and shows an empty state with New run.
- A newer execution on a later history page is selected after all pages load; a direct execution link is never replaced by that default.
- Switching repository during paging or submission cannot display results in the wrong repository.
- Overriding configuration-owned repository URL or base branch is rejected consistently in REST, CLI, and A2A submission.
- Inline instructions and accepted snapshots stay unchanged after configuration edits; old history remains readable.

## File structure and decisions

- Add `internal/definition/catalog.go`, `catalog_load.go`, and `catalog_test.go` for catalog models, startup validation, and repository/workflow lookup. Reuse this package's strict YAML decoder and workflow validation; do not introduce a parallel schema implementation.
- Add `config/factory.yaml` containing `schema_version: 1`, `repositories` keyed by stable repository ID, and `workers` keyed by stable worker ID. Worker values contain the existing queue, revision, workspace owner, and operations fields. Repository fields are `url`, `base_branch`, and `workflows` (a map of named workflow IDs to `{template, instructions}`). Several named workflows may reference one template. Keep shared template definitions in separate `config/workflow-templates/*.yaml` files; derive `Definition.Name` from the filename rather than authoring duplicate identity. Each workflow retains its own schema version, step graph, and inline instructions.
- Replace `config/workers/*.yaml` and `WORKER_DIR` with worker entries in the main configuration. Add `FACTORY_CONFIG`, defaulting to `config/factory.yaml`, for the API and workers. API additionally reads `WORKFLOW_TEMPLATE_DIR`, defaulting to `config/workflow-templates`. Mount main configuration into the API and workers; only the API needs the workflow directory. Workers retain `WORKER_ID`.
- Reuse `with.instructions.value: |` for inline step instructions. New catalog workflows reject `instruction_files`; retain old worker-side support where existing accepted snapshots need it.
- Extend `definition.Execution` with optional `repository_id` and optional configuration provenance fields, using `omitempty` so legacy snapshots can still decode and preserve their serialized form. Preserve existing Git-source fields for reading old history; new executions identify configuration by a canonical content digest instead of inventing a target-repository source commit.
- Keep historical repository URLs in the existing database field. Resolve configured ID to URL for history filtering; selected IDs are also captured in new accepted snapshots. No new repository tables, migrations, or background synchronization in this PR. URL renames and formal provider identity reconciliation are deferred.
- Keep generated wire types out of catalog and workflow domain models. New public catalog responses expose IDs, repository context, enabled workflows, and user input declarations; omit full instructions and private deployment settings.

## Task 1: Load and validate the static catalog

**Files:** Create `internal/definition/catalog.go`, `catalog_load.go`, `catalog_test.go`, `config/factory.yaml`, `config/workflow-templates/software-change.yaml`; modify `internal/definition/workers.go` to reuse worker validation for keyed entries and `internal/definition/resolve.go` to expose reusable definition validation.

**Interfaces:** Produce `LoadCatalog(path, templateDir string) (*Catalog, error)`, `(*Catalog).Repository(id string) (RepositoryConfig, bool)`, `(*Catalog).Template(id string) (Definition, bool)`, `(*Catalog).Workers() map[string]WorkerDescriptor`, `LoadFactoryWorkers(path string) (map[string]WorkerDescriptor, error)` for worker processes without workflow files, and `ValidateDefinition(Definition, map[string]WorkerDescriptor) error`. `RepositoryConfig` contains ID, URL, base branch, and a map of named workflows. Each `RepositoryWorkflow` contains `Template string` and `Instructions map[string]string`, keyed by agent step ID. Catalog fields stay private; getters return detached values. Own `EnvFactoryConfig`, `DefaultFactoryConfig`, `EnvWorkflowTemplateDirectory`, and `DefaultWorkflowTemplateDir` constants here.

- [x] Write `TestLoadCatalog` covering configured `homelab` with zero executions, filename-derived template IDs, missing workflow files, duplicate IDs across `.yaml` and `.yml` files, invalid references, unsupported operations, duplicate YAML keys, invalid repository URLs/branches, and unknown fields. Check the external keys literally, e.g. `require.Equal(t, "homelab", repository.ID)`.
- [x] Write `TestLoadCatalogMountedFiles` using projected `..data` symlinks for factory and workflow files, and `TestCatalogRejectsInstructionFiles`. Validate against the whole definition and worker catalog before API startup succeeds, not only at first submission. Test `LoadFactoryWorkers` with no workflow directory present; it reads main configuration and validates its worker entries without loading workflow files.
- [x] Run `go test ./internal/definition -run 'TestLoadCatalog|TestCatalog'`; confirm the new tests fail for the missing catalog implementation.
- [x] Implement the interfaces. Reuse `readWithin`, `decode`, and existing validation. Read each template file through `readWithin`, reject an authored `name`, and pass its content through `Parse` with the filename-derived name. Preserve explicit zero policy and unknown-field validation. Do not embed workflow bodies in `factory.yaml` or add a target-repository fallback. Use existing file limits initially, with named catalog-specific constants if the aggregate limit must differ. Compute a deterministic canonical catalog digest after deriving definition names.
- [x] Move the existing software-change graph and inline instruction text into `config/workflow-templates/software-change.yaml` without changing step routing or execution semantics. Example repository entries must be explicit configuration, not a hidden bundled workflow fallback.
- [x] Test two named workflows in one repository referencing the same template with different implementation/review instructions. Validate override step IDs and agent capability at startup. During resolution, replace only configured step instructions, retain omitted defaults, and ensure neither the shared template nor another named workflow changes. Freeze the selected repository workflow ID and referenced template ID alongside effective instructions. Do not add workflow-specific input defaults in this PR.
- [x] Run `go test ./internal/definition` and commit as `feat(config): load deployment-owned repository and workflow catalog`.

## Task 2: Define the catalog and submission wire contract

**Files:** Modify `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go`, `pkg/factoryapi/routes.go`, `pkg/factoryapi/spec_test.go`, `internal/api/rest_test.go`, `internal/api/response_contract_test.go`; update API adapters in the next task before requiring the whole tree to compile.

**Interfaces:** `JobRequest` gains required root `repository` containing the configured ID, alongside `workflow`, optional `job_id`, and `inputs`. `GET /api/repositories` returns paginated configured entries `{id,url,base_branch,workflows}`, including unused repositories. `GET /api/repositories/{repository_id}/workflows` returns named repository workflow IDs, referenced template IDs, and user input declarations. Keep `GET /api/jobs?repository=<url>` as the existing history contract.

- [x] Specify the new schemas and endpoint in OpenAPI first. Catalog reads are public and independent of history/database availability. Exclude configuration-supplied `repository` and `base_branch` from user-input metadata; expose the remaining current declarations including defaults and required flags.
- [x] Mark only REST `POST /api/jobs` as public and remove its obsolete authentication failure responses. Preserve history-intake and other endpoint security. A2A continues its current endpoint authentication while using the same application selection rules.
- [x] Add contract assertions for stable IDs, an unused configured repository, enabled input declarations, and submission with no Authorization header.
- [x] Run `go generate ./api`, then `go test ./pkg/factoryapi`. Generated output is never hand-edited. Commit contract and generated output with the matching adapters in Task 3 if necessary to keep the commit buildable.

## Task 3: Resolve submissions from configuration and wire entry points

**Files:** Modify `internal/api/{messages,jobs,submission,wire,repositories,http,auth,a2a}.go`, add `internal/api/catalog.go` and tests, modify `internal/definition/{execution,freeze}.go` as needed, `cmd/api/main.go`, `cmd/submit/{main,wire}.go`, and affected REST/A2A/CLI tests. Remove the live dependency on `internal/repositoryworkflow` once its callers are gone.

**Interfaces:** `api.Request` gains `RepositoryID string`; `TemporalJobs` receives `Catalog *definition.Catalog` instead of the repository workflow loader. Add `(*Catalog).ResolveSubmission(jobID, repositoryID, workflowID string, inputs map[string]string) (Execution, error)` as the configuration-resolution boundary, calling existing `definition.Resolve` and freezing after adding provenance. Supply catalog reads through `api.Config.Catalog`.

- [x] Add failing tests `TestSubmitConfiguredWorkflow`, `TestSubmitRejectsRepositoryOverrides`, and `TestSubmissionSnapshotIsDetached`. Assert enabled selection, configuration-injected URL/base branch, preserved task inputs, effective inline instructions, captured repository/workflow/template IDs and digest, no Git workflow fetch, and unchanged duplicate-job acknowledgement.
- [x] Test unknown repository/workflow, a workflow not enabled for the selected repository, task-input validation, and mutation of original catalog values after resolving. Retain legacy snapshot decode and history/replay fixtures.
- [x] Test public REST submission with no token and with a configured token, while unauthenticated history intake, artifact publication, cancellation, and A2A retain their previous policy. Do not make all POST routes public.
- [x] Run focused tests to observe failures, implement the catalog resolution and startup injection, and replace repository-based lookup. Copy inputs before injecting repository context; reject any client-supplied `inputs.repository` or `inputs.base_branch`.
- [x] Implement generated catalog handlers as transport translation over the catalog. Keep existing history filtering by URL; the dashboard already has the selected catalog entry's URL. Catalog responses must work when `History` is nil.
- [x] Update CLI `--repository` to accept configured ID, remove the submission `--base-branch` override, and include the ID in A2A `metadata.factory.repository`. Keep A2A's existing authentication and update its description/examples accordingly.
- [x] Run `go test ./internal/api ./internal/definition ./internal/schedulerhistory ./cmd/api ./cmd/submit ./pkg/factoryapi`. Commit as `feat(api): submit configured workflows by repository id`.

## Task 4: Implement repository paths and newest-run selection

**Files:** Modify `internal/dashboard/dashboard.go`, `internal/dashboard/dashboard_test.go`, `internal/dashboard/static/{app,state,render}.mjs`, `internal/dashboard/state.test.mjs`, `internal/api/{http,auth}.go`, `internal/api/dashboard_root_test.go`; create `internal/dashboard/static/routes.mjs` and `internal/dashboard/routes.test.mjs`.

**Interfaces:** Export `repositoryPath(repositoryID)`, `runPath(repositoryID, jobID)`, and `parseRoute(pathname)` from `routes.mjs`; parsed routes carry `{repositoryID, jobID}`. Export `newestJob(jobs)` from `state.mjs`. Catalog state contains entries keyed by repository ID rather than URL strings.

- [x] Add route tests with literal paths `/repositories/homelab/runs` and `/repositories/homelab/runs/change-1`, plus unknown/malformed paths. Test fresh GET and HEAD deep links serve the dashboard without swallowing `/api/*` or nonexistent static assets.
- [x] Test `newestJob` with shuffled timestamps, a newer run delivered on a later page, deterministic ties, and missing timestamps. Choose descending valid start time, then job ID as a stable tie-breaker; missing times follow known times.
- [x] Add paging/navigation tests: load all existing run pages before default selection, stop when cursor completes or stops advancing, preserve explicit job selection, cancel stale repository loads, and distinguish a history error from a genuinely empty repository. Keep each HTTP read bounded and cancellable.
- [x] Run `node --test internal/dashboard/state.test.mjs internal/dashboard/routes.test.mjs` and focused Go dashboard tests to confirm failures.
- [x] Implement paths and popstate using the existing state revision/cancellation pattern. Root selects the first configured repository; repository routes select the latest run once paging completes and replace the route with its execution path. Explicit run links retain their run. With no runs, retain the repository Runs path.
- [x] Resolve the selected catalog ID to its URL only when querying the current history endpoint. Catalog URLs never become route identity. Preserve the existing event window, SSE reconnect, replay, scrolling, and source inspection behavior.
- [x] Run `go test ./internal/dashboard ./internal/api` and both Node test files. Commit as `feat(dashboard): navigate configured repositories and run paths`.

## Task 5: Implement the agreed New run UI

**Files:** Modify `internal/dashboard/static/{index.html,style.css,app.mjs,render.mjs,state.mjs}`; add `internal/dashboard/static/submission.mjs` and `internal/dashboard/submission.test.mjs`; extend `internal/dashboard/dashboard_test.go` and relevant Node tests.

**Interfaces:** `submission.mjs` exports `submissionBody(repositoryID, workflowID, values)` and `submitRun({fetchImpl, signal, repositoryID, workflowID, values, jobID})`. It posts the generated-contract-compatible request to `/api/jobs` without Authorization and returns its accepted submission. Expose the module through dashboard asset registration.

- [x] Add request tests asserting literal root `repository: "homelab"`, `workflow: "maintenance"`, task/working-branch/optional issue URL in inputs, and no repository URL/base-branch override. Cover 400/500/network errors and a successful 202 with `job_id`.
- [x] Test double-submit prevention, preserving form input on errors, and repository switching while a request is in flight. Allocate and retain one job ID for a submission attempt so a retry after a lost response does not create another execution.
- [x] Run the new tests to observe failures, then implement the shared New run dialog. Obtain enabled workflow choices and user inputs from the catalog endpoint. Do not copy prototype markup wholesale or hardcode a workflow graph into the UI.
- [x] Match the approved mock: navbar repository selector; one sidebar run list and New run action; right-hand progress/output; empty state with another button opening the same modal. No overview, workflow-launch card, metrics, or duplicate right-hand history list.
- [x] On acceptance, navigate to the returned job ID immediately, showing queued/waiting state while history catches up. Refresh history without discarding the accepted execution. Preserve the original repository context if the user switches while the request is pending.
- [x] Run `node --test internal/dashboard/*.test.mjs` and `go test ./internal/dashboard ./internal/api`. Update CI's Node command to include the added test files. Verify desktop/mobile layout, keyboard dialog operation, empty state, populated repositories, and direct-link refresh in a browser when available.
- [x] Commit as `feat(dashboard): trigger configured workflows from the run dialog`.

## Task 6: Mount configuration and verify the complete change

**Files:** Modify `compose.yaml`, `compose.mock.yaml`, `tests/ci/compose.yaml`, integration tests under `tests/integration/`, affected fixtures, `README.md`, `docs/workflow-contract.md`, `docs/how-it-works.md`, `.github/workflows/ci.yml`, and Dockerfile configuration-copy declarations if needed. Add fixture catalog files alongside the relevant Compose fixtures.

**Interfaces:** API reads `FACTORY_CONFIG` and `WORKFLOW_TEMPLATE_DIR`; workers read `FACTORY_CONFIG` and retain `WORKER_ID`. Remove `WORKER_DIR`. Compose mounts the same Git-owned files an equivalent ConfigMap would project. No Kubernetes API dependencies.

- [x] Add integration coverage where the target fixture repository has no `.midnight/workflows` directory, but deployment configuration runs a named workflow referencing software-change with inline instructions. Keep the existing retry/recovery/replay checks meaningful.
- [x] Include an unused configured repository and verify catalog visibility plus an empty history query. Verify public submission and protected history intake together. Record that edits require restart and do not mutate an already accepted snapshot.
- [x] Mount factory YAML into API/workers and the template directory into API in Compose and document an equivalent ConfigMap/file layout. Update CLI/A2A examples, ownership diagrams, authentication descriptions, and API-generation instructions. Keep operational model selections and secrets in their existing deployment layer.
- [x] Run `go generate ./api` and confirm no generated diff remains; run `node --test internal/dashboard/*.test.mjs`, `scripts/ci-go.sh`, and `scripts/ci-integration.sh`. Inspect every result. Request normal tool escalation if Docker/network access is blocked; do not claim unrun checks passed.
- [x] Run `git diff --check` and review the whole change against the spec and mock. Commit as `test(config): verify mounted configuration and dashboard submission` with related docs/fixtures.
- [x] Prepare one PR covering configuration and UI. Describe the intentional submission contract change and completed validation. A homelab manifest rollout can follow once the application image is available; do not access clusters or deploy as part of this plan.

## Handoff and self review

The six tasks cover configuration identity/ownership, portable workers, catalog queries, frozen submission, all existing entry points, history preservation, public triggering, and the approved UI. Existing SQL and pagination remain unchanged. Browser behavior is checked separately from mocked JavaScript tests. Implemented on regular branch `feat/static-factory-ui`, as requested. Verification and independent review results are recorded in the matching verification notes.
