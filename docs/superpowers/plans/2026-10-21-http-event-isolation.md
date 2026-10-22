# HTTP event delivery and storage isolation implementation plan

> Historical implementation plan. Shared API connection/authentication settings
> have since changed; use the current [README](../../../README.md) for configuration.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver complete original agent events and reports over HTTP while removing shared worker/API storage and terminal archives.

**Architecture:** Keep the existing immutable originals, provider transforms, background processing, PostgreSQL summaries, and query/SSE contracts. Stream large bodies into API-owned artifact storage before acknowledging their source envelopes. Workers retain private delivery state and recovery receipts; process output reaches container logs independently of event delivery.

**Tech Stack:** Go, generated OpenAPI clients/server, net/http, existing artifact store, PostgreSQL, Temporal, Docker Compose. No new parsing library or broker.

**Spec:** [Approved design](../specs/2026-10-21-http-event-isolation-design.md).

**Status:** Implemented. Independent review findings were fixed with regression tests; see the verification record below. The checkboxes retain the original execution brief; task-by-task evidence is recorded in the implementation commits.

## Global constraints

- Read repository `AGENTS.md` and the complete approved spec before implementation. Work on the existing feature branch in an isolated checkout when required by the execution skill; preserve unrelated research files.
- Keep every original Codex frame, supplied prompt/context, model/session fact, process outcome, acceptance fact, and existing usage semantics. Unknown/malformed originals remain available with interpretation diagnostics.
- No new raw `output.chunk` or `streams.completed` history records. Keep historical readers and old artifacts readable.
- No shared worker/API writable volume, no third-party parser, no NATS, no new service, no transform-on-read redesign, and no new provider adapter.
- Retain generations/reprocessing, commit-ordered cursors, Temporal collection, and provider transforms. Stronger common payload schemas remain a separate follow-up.
- HTTP contracts precede implementation; regenerate pinned tools, never edit generated Go. Keep domain types independent of generated wire types. Do not modify applied SQL migrations; no database schema change is anticipated.
- Stage bytes durably before calling them captured. Delete queued bodies only after exact source-record acknowledgement. Delivery/logging failures after process launch must not request another model invocation.
- Use named operational constants, context-aware I/O/logging, explicit stream ownership, and bounded memory. Keep dependency construction in composition roots.

### Initial limits and configuration

| Limit | Decision |
| --- | --- |
| Binary upload | `artifact.UploadBodyLimit = 64 << 20` bytes, enforced while streaming, including unknown-length bodies. This is an initial operational bound, not a provider protocol limit. |
| HTTP operation deadlines | `factoryclient.UploadTimeout = 2 * time.Minute`; preserve the existing 10-second ingestion deadline as `factoryclient.IngestTimeout`. Independently enforce `api.artifactUploadReadTimeout = 2 * time.Minute` on upload request reads; no global timeout change to SSE. |
| Inline representation | Set `history.InlineBodyLimit = 4 << 20` (4 MiB), agreed with the user. Larger bodies use HTTP upload, never a shared path. |
| Queue envelope | Raise `capture.recordDiskLimit` from 512 KiB to `8 << 20` bytes to accommodate a base64-encoded 4 MiB body and bounded envelope metadata. |
| Database storage | Source bodies above 4 MiB live in API-owned artifact files; their PostgreSQL source row holds the reference/metadata and no inline body. Normalized payloads above 64 KiB retain the existing source-reference representation. The 64 MiB upload ceiling is not a database row size. |
| Batch ingestion | Keep 128 records; set `history.BatchBodyLimit = 8 << 20` decoded envelope/body bytes and `history.HTTPBodyLimit = 16 << 20` encoded HTTP bytes. The head record must fit including envelope overhead; uploaded bytes do not consume this batch budget. |
| Interpretation | Keep the 16 MiB parser limit. Larger originals up to the upload bound remain retrievable with the existing unsupported-processing diagnostic; do not claim they were normalized. |
| Timeline payload | Keep the 64 KiB payload-reference threshold. The original content remains available through source/artifact reads. |
| Worker storage | Keep the configurable 1 GiB default outbox capacity, now counting envelopes, staged bodies, and quarantine. |
| Process log entries | Use `logging.StreamChunkSize = 16 << 10` input bytes per JSON log entry, with base64 bytes, stream identity, byte offset, and available job/session correlation. |

Reuse `HISTORY_INGEST_URL` and `HISTORY_INGEST_TOKEN` for the internal HTTP publisher, including Claude report publication. Either both are set or neither is set. Codex/mock capture remains opt-in through those settings; Claude gains logging and report upload, not event parsing. If publication is unconfigured, report activities fail explicitly before invoking the model; ordinary agent operations still log without history capture. API upload uses the existing internal ingestion credential boundary.

## Review focus

1. A proxy loses an upload or ingestion response: retry the same identities, retain local data until the envelope receipt, and produce one visible event (Tasks 1 and 3).
2. Storage fills or becomes unwritable while stdout/stderr are busy: count body bytes, report incomplete capture, and continue draining without retrying successful model work (Tasks 2 and 4).
3. An upload is oversized, truncated, chunked, or cancelled: publish no partial artifact; preserve pending worker data and report a specific error (Tasks 1–3).
4. A report is accepted before API failure or worker restart: publish from private accepted state without a second model invocation (Task 5).
5. An existing installation has shared artifacts, receipts, and pending envelopes: retain its evidence and recovery state before unmounting; prove new operation across different mounts (Task 6).

## File responsibilities

| Files | Responsibility |
| --- | --- |
| `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go` | Binary upload contract and generated bindings. |
| New `internal/api/artifact_upload.go`; existing `history_auth.go`, `validation.go` | Authenticated streaming upload transport; route-specific validation without buffering binary bodies. |
| `internal/artifact/store.go`; new `internal/artifact/identity.go`, `limits.go`; `internal/history/limits.go` | Existing API storage, shared content identity calculation/upload limit, and consistent inline/batch/HTTP cutoffs. |
| New `internal/factoryclient/client.go`, `artifacts.go`, `history.go` | Generated-client adaptation for the two internal HTTP operations, credentials, deadlines, response validation. |
| `internal/capture/outbox.go`; new `outbox_body.go` | Private durable queue envelopes and optional bodies, quota, recovery, acknowledgement cleanup. |
| `internal/capture/sender.go` | Upload-before-envelope delivery and existing retry/quarantine policy. |
| `internal/capture/session.go`, `framer.go` | Preserve complete provider frames and metadata without terminal archives. |
| `internal/harness/briquettes.go`, `streams.go`, mock implementation; new `internal/logging/streams.go` | Drain output once, independent log writers and optional capture observer. |
| `internal/agent/activity.go`, `report.go`, `implement.go`, `review.go`; `internal/gitops/activity.go` | Separate private receipts from remote publication; accepted report recovery. |
| `cmd/worker/config.go`, `history.go` | Construct private stores, HTTP publisher, logging sinks, capture, and delivery. |
| `compose.yaml`, `tests/ci/compose.yaml`, integration tests, `README.md` | Deployment isolation, migration guidance, end-to-end evidence, consumer content retrieval instructions. |

Keep focused tests beside each changed package. New files listed here own real responsibilities; do not add unrelated layers or restructure history processing.

---

### Task 1: Authenticated streaming content publication

**Files:** Modify `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go`, `internal/api/history_auth.go`, `validation.go`, `internal/artifact/store.go`, `internal/history/limits.go`, and `internal/capture/outbox.go` for its envelope limit; create upload, identity, limits, and factoryclient files listed above plus adjacent `_test.go` files. Update existing API contract tests and inline/body-size tests.

**Interfaces:**
- Produce OpenAPI operation `UploadArtifact`: `POST /internal/jobs/{id}/artifacts`, required binary body with its content type, existing `ArtifactReference` response on HTTP 200; document 400/401/413/415/500/503 failures. Use generated streaming reader/server response types, not handwritten wire structs.
- Produce `artifact.NewReference(mediaType, digest string) (artifact.Ref, error)`; preserve the current SHA-256 digest and media-type-plus-digest ID algorithm. Reuse it from `Store.Put` and later outbox staging.
- Produce `factoryclient.New(baseURL, token string) (*Client, error)`, `(*Client).Put(context.Context, string, string, io.Reader) (artifact.Ref, error)`, and `(*Client).Ingest(context.Context, []history.Record) ([]string, error)`.
- Produce `factoryclient.ResponseError{StatusCode int}` implementing `error` for non-success responses. Preserve cancellation/error wrapping and bound error/receipt reads. Consumers own retries; the client does not retry a consumed reader.

- [ ] **Write failing contract/storage/client tests.** Include these assertions as table cases in appropriately named tests:

```go
// TestUploadArtifactContract: authenticated 2 MiB stream, identical retry,
// wrong/missing credential, invalid job, unsupported media type, no artifact store.
if !bytes.Equal(downloaded, original) || first != repeated { t.Fatal("content changed") }
// TestUploadArtifactRejectsPartial: cancellation, broken reader, 64 MiB + 1,
// both declared length and chunked input; artifact manifest must not be published.
if published { t.Fatal("partial artifact became visible") }
// TestUploadValidationStreams: controlled reader blocks before EOF; storage must
// start receiving bytes before EOF rather than middleware buffering the body.
// TestFactoryClient: bad receipt/ref, oversized receipt, redirect, timeout,
// cancellation, and returned status must remain distinguishable with errors.As/Is.
// TestInlineBodyCutoff: 4,194,304 decoded bytes validate inline, 4,194,305 do not;
// a full encoded envelope fits the 8 MiB queue limit and 8/16 MiB batch/HTTP limits.
// TestMaxInlineBatch: full-size inline events with envelope metadata are split
// into deliverable batches rather than leaving the first record queued forever.
```

- [ ] **Run** `go test ./internal/api ./internal/artifact ./internal/factoryclient ./internal/history ./internal/capture`; new operation/client/inline-boundary tests must fail before implementation.
- [ ] **Define and generate the contract:** document the new inline/batch/HTTP cutoffs in `SourceBody` and ingestion documentation, then run `go generate ./api`. Set the domain, queue, and request limits consistently; update existing literal boundary tests, including PostgreSQL API integration HTTP-size cases. Keep upload auth before body consumption. Match the generated operation safely; do not extend the current exact-path check with an unchecked URL prefix.
- [ ] **Implement upload and client.** Keep `Store.Put` streaming; enforce `http.MaxBytesReader` before it sees the body, map `*http.MaxBytesError` to 413, reject unsupported content types, and leave no valid manifest after a failed read. Apply an upload-only read deadline with `http.ResponseController`, so a stalled body read actually unblocks; clear it on return and test it with a real HTTP server. Do not rely solely on a context deadline to interrupt a blocked request reader. Use upload-specific OpenAPI validation excluding binary body decoding while retaining path/header/auth checks; leave JSON route validation intact. Accept the media types already used by capture and reports (`application/json`, `application/x-ndjson`, `text/markdown`), plus `application/octet-stream`; preserve the accepted media type in content identity. Move existing sender URL/token, no-redirect, and generated ingestion-client construction into `factoryclient`; apply per-operation deadlines without a shorter global client timeout. Verify upload references against streamed content identity and preserve exact ingestion receipt IDs for the sender to check.
- [ ] **Verify** the focused tests pass; run `go generate ./api` twice and confirm the second run changes no generated output. Assert the embedded contract validates and existing artifact-download/job/history wire tests still pass.
- [ ] **Commit:** `feat(api): stream authenticated artifact uploads`.

### Task 2: Durable private outbox bodies

**Files:** Modify `internal/capture/outbox.go`; create `outbox_body.go` and adjacent tests. Consume Task 1's identity helper; preserve existing envelope-only entry compatibility.

**Interfaces:**
- Preserve `Append(context.Context, history.Record) error`, `Pending(context.Context, int, int) ([]history.Record, error)`, `Ack(context.Context, []string) error`, and `Quarantine(context.Context, string) error`.
- Produce `(*Outbox).AppendContent(ctx context.Context, record history.Record, mediaType string, source io.Reader, size int64) error`. It fills `record.Body` internally; caller supplies stable envelope identity and empty body. Inline bodies stay inline; large bodies gain an expected artifact reference and a private staged body.
- Produce `(*Outbox).OpenBody(ctx context.Context, recordID string) (io.ReadCloser, bool, error)`. The boolean distinguishes locally staged content from inline/legacy reference-only entries. A missing body declared by a new entry is an integrity error, never treated as a legacy remote reference.

- [ ] **Write failing tests** `TestOutboxBodyRecovery`, `TestOutboxBodyQuota`, `TestOutboxBodyAcknowledgement`, and `TestOutboxLegacyRecovery`:

```go
// An 8 MiB source streams into a queue bundle, survives reopen, and compares exactly.
if !bytes.Equal(recovered, original) { t.Fatal("lost original bytes") }
// 512 KiB and exactly 4 MiB remain inline; 4 MiB + 1 uses a staged body and
// expected artifact ref. Each survives restart and reaches the API without 413.
// A body exceeding quota, shorter/longer than declared, or failing mid-read never
// publishes a pending envelope. Count envelope + body + retained quarantine bytes.
// Crashes before/after bundle rename leave either no committed entry or a complete
// recoverable entry. Ack/quarantine moves or removes the envelope and body together.
if pendingAfterUploadOnly == 0 { t.Fatal("upload is not record acknowledgement") }
// Existing single-file envelopes still recover with identical IDs and bodies.
```

- [ ] **Run** `go test ./internal/capture -run 'TestOutbox'`; verify new assertions fail.
- [ ] **Implement private bundles.** Stage a queue entry in a temporary directory with `record.json` and optional `body.data`; stream/hash and verify exact size before publication. Sync files and the bundle, rename into pending, then sync the parent before returning success. Reuse named permissions/path constants and the existing exclusive lock. Count in-progress reservations as well as committed/quarantined bytes; reclaim abandoned uncommitted bundles on recovery. Keep old single-file entries readable. Quarantine complete bundles atomically; acknowledge only requested known identities and durably remove their bundles. Do not build a second artifact service, shared content cache, or reference-counting system.
- [ ] **Verify** all outbox tests pass, including cancellation, unwritable storage, duplicate identity conflicts, corrupt/missing declared body, quota after restart/quarantine, and cleanup failure recovery. No unbounded body read is allowed.
- [ ] **Commit:** `feat(capture): spool event bodies in the private outbox`.

### Task 3: Upload before acknowledging source records

**Files:** Modify `internal/capture/sender.go`, its tests, and worker delivery construction needed to keep the build green. Consume Tasks 1–2.

**Interfaces:**
- Define sender-owned `DeliveryClient` with `Put(context.Context, string, string, io.Reader) (artifact.Ref, error)` and `Ingest(context.Context, []history.Record) ([]string, error)`.
- Change constructor to `capture.NewSender(box *Outbox, client DeliveryClient) (*Sender, error)`; preserve `Deliver(context.Context) error` and `Run(context.Context) error`.

- [ ] **Write failing tests** `TestSenderUploadsBeforeIngest`, `TestSenderLostReplies`, `TestSenderRestartAfterUpload`, and `TestSenderUploadFailureRetainsBody`:

```go
// Ingest observes the API-owned object before accepting its source reference.
if uploadOrder >= ingestOrder { t.Fatal("reference preceded its content") }
// Lose successful upload reply, then source receipt; reopen queue/client and retry.
// The server receives the same artifact/record identities; the queue remains until
// the complete exact receipt and then releases both envelope and body.
if originals != 1 || visibleEvents != 1 { t.Fatal("delivery was not idempotent") }
// Ref mismatch, 413, unavailable API, and cancellation retain attributable body data.
```

- [ ] **Run** `go test ./internal/capture -run 'TestSender'`; verify the new cases fail.
- [ ] **Implement delivery.** Open each staged body for upload and close it on every path. Compare returned reference to the queued expected reference before ingestion. Repeat uploads safely after restart rather than introducing another persisted delivery-state machine. Preserve batching, exact receipt validation, and existing backoff. Keep permanent invalid envelopes in quarantine with their bodies; oversized content remains retained with an explicit diagnostic rather than deleting it or rerunning the model. Legacy remote-only refs can be ingested after the deployment migration in Task 6; never resolve a worker path from the API.
- [ ] **Verify** sender/outbox and factoryclient tests pass; test partial/extra/duplicate receipt IDs and batch splitting still preserve the correct bodies and ordering.
- [ ] **Commit:** `refactor(capture): deliver queued content before source envelopes`.

### Task 4: Capture provider events and log process output independently

**Files:** Modify `internal/capture/session.go`, `framer.go` only as needed, `internal/harness/briquettes.go`, `streams.go`, mock implementation, `internal/agent/activity.go`, `cmd/worker/config.go`, `history.go`; create `internal/logging/streams.go` and tests. Remove obsolete capture mirror implementation/tests after replacing their output guarantees.

**Interfaces:**
- Extend capture-owned `RecordAppender` with Task 2's `AppendContent` signature; change factory to `capture.NewFactory(records RecordAppender, model history.Model) *Factory`. Preserve session lifecycle methods and `harness.Observer` semantics.
- Replace `harness.Request.LogPath` with `Stdout, Stderr io.Writer`; keep optional `Observer`. The harness owns and joins both drains before `ProcessExited`, with or without an observer.
- Produce `logging.NewStreamWriter(ctx context.Context, logger *slog.Logger, stream string) io.Writer`. The composition root provides distinct JSON loggers for container stdout/stderr; `agent.Activities` receives these as `StdoutLogger, StderrLogger *slog.Logger` and constructs per-invocation stream writers after session correlation is known.

- [ ] **Write failing tests** `TestSessionKeepsOnlySemanticHistory`, `TestContainerOutputWithoutHistory`, `TestContainerOutputDuringDeliveryFailure`, and `TestStreamWriterReconstructsBytes`:

```go
// Enabled/disabled/offline capture; Codex, mock, and Claude execution paths.
// Reassemble binary/split-UTF8 data from <=16384-byte input chunks by stream/offset.
if !bytes.Equal(loggedStdout, stdout) || !bytes.Equal(loggedStderr, stderr) {
    t.Fatal("container output missing or duplicated")
}
// Persist full prompts/context/model metadata and 8 MiB original JSONL including
// unknown fields, a large integer, malformed lines, and the final partial line.
if rawChunks != 0 || completedArchives != 0 || harnessLogs != 0 { t.Fatal("archive capture remains") }
// A full/unwritable outbox degrades capture while both pipes drain to EOF;
// successful process result and response acceptance are not turned into retries.
```

- [ ] **Run** `go test ./internal/capture ./internal/harness ./internal/logging ./internal/agent`; verify new assertions fail before changing behavior.
- [ ] **Implement stream separation.** Capture frames only stdout into `AppendContent` and preserves worker metadata/lifecycle; stderr remains diagnostic. Remove complete stream temp files, archive publication, raw chunk envelopes, `harness.log`, and capture-driven process mirroring. Retain bounded JSONL spill files and incomplete-capture/gap behavior. Cap a live frame's spill file at named `capture.FramingBodyLimit = 64 << 20` bytes; an oversized live frame is explicitly incomplete capture, never a truncated queued original. Discard its remaining bytes until the next line boundary while still logging/draining all output, then resume framing. Already queued data survives delivery-limit errors. Always drain both harness pipes into their respective log writer and optional observer; logging/capture errors must not abandon draining or change successful process work into model retry. Preserve cancellation, process-group cleanup, and drain joining. Mock output must take this same delivery path. Log bytes exactly once; retain session correlation when capture supplies it and job/attempt correlation otherwise.
- [ ] **Verify** focused tests pass. Include a streamed oversized frame followed by a valid frame: spill size stays bounded, the gap is visible, the valid frame is captured, and process output remains complete. Retain historical `output.chunk`/`streams.completed` transformer/read compatibility. Assert report/implementation/review response acceptance, process failure, model selection metadata, session completion, and private CLI scratch files still behave correctly.
- [ ] **Commit:** `refactor(harness): separate container logs from event capture`.

### Task 5: Remote reports and private recovery receipts

**Files:** Modify `internal/agent/report.go`, `activity.go`, `implement.go`, `review.go`, relevant agent tests, `internal/gitops/activity.go` and tests, `cmd/worker/config.go`, `history.go` and tests. Add focused `report_test.go` if needed.

**Interfaces:**
- Define agent-owned `ContentPublisher` with `Put(context.Context, string, string, io.Reader) (artifact.Ref, error)`; add `Activities.Publisher ContentPublisher`.
- Define agent-owned `ReceiptStore` with `LoadReceipt(context.Context, execution.Invocation, string, any) (bool, error)` and `SaveReceipt(context.Context, execution.Invocation, string, any) error`; replace `Activities.Artifacts` with `Activities.Receipts ReceiptStore`. Git operations likewise receive private receipts, not an HTTP publisher; keep their interface local to their consumer if substitution is needed.
- Preserve `Report(context.Context, ReportInput) (ReportResult, error)` and all workflow result/ref contracts. Use existing artifact receipt helpers for private accepted reports under named `accepted-reports` storage, analogous to accepted implementations.

- [ ] **Write failing tests** `TestReportRecoversAcceptedContent`, `TestReportLostUploadResponse`, `TestReportRequiresPublisherBeforeModel`, and `TestWorkerPrivateReceipts`:

```go
// First invocation accepts a report, persists it, then upload fails. Recreate
// activities and publisher; retry downloads the complete API-owned Markdown.
if harnessCalls != 1 || recovered.Report != expectedRef { t.Fatal("report recovery reran model") }
// Input/identity mismatch never reuses another report; completion receipt appears
// only after successful publication. Existing completion receipts still recover.
// No configured publisher fails before invocation; disabled/offline history does
// not remove process logging. Git/review/implementation receipts stay private.
```

- [ ] **Run** `go test ./internal/agent ./internal/gitops ./cmd/worker`; confirm new report/private-storage assertions fail.
- [ ] **Implement report recovery.** Check completion receipt first, then load accepted report for the exact invocation/input. The acceptance callback validates and durably stages summary/content before returning success. Publish outside model invocation, save the completed result only after upload success, and resume publication from accepted state on retry. Preserve accepted state until completion is durable. Reuse existing private receipt/lease patterns rather than introducing a new job queue. Validate publisher configuration before launching report work; an offline configured publisher can recover later.
- [ ] **Wire dependencies.** Build the HTTP client once per worker and share it with sender/publisher. Load paired HTTP settings for all agent backends, start event capture only for Codex/mock, and supply container loggers independently. Default worker receipts to `WORKSPACE_ROOT/receipts/<worker-id>` with named path constants; retain an explicit `ARTIFACT_DIR` override only as private worker state. API `ARTIFACT_DIR` continues to own downloaded artifacts. Update implementations/reviews/Git consumers and tests without changing input digest or receipt identities.
- [ ] **Verify** agent/Git/worker tests pass, including restart after acceptance, cancellation, receipt-write failure after successful upload, existing receipt compatibility, and no additional history session on report publication retry.
- [ ] **Commit:** `refactor(agent): publish reports over HTTP with private recovery`.

### Task 6: Prove deployment isolation and document cutover

**Files:** Modify `compose.yaml`, `tests/ci/compose.yaml`, `tests/integration/history_test.go`, `compose_test.go`, supporting integration fixtures as needed, and `README.md`. Document current storage ownership and recovery in `docs/operations/storage-and-recovery.md`.

**Interfaces:** No new application interface. API alone mounts `artifacts:/artifacts`; coder and reviewer retain separate workspace volumes containing their own receipts/outbox. GitHub/orchestrator do not inherit an artifact mount. Read-only repository fixtures in CI are not artifact transport and can remain.

- [ ] **Write failing tests** `TestHistoryAcrossIsolatedVolumes`, `TestReportUploadRecoveryAcrossRestart`, and `TestComposeArtifactIsolation`:

```go
// Inspect actual Docker Mounts: worker artifact/recovery sources and writable
// API artifact source are different mount sources; API cannot read worker state.
if apiArtifactMount == workerStateMount { t.Fatal("shared runtime storage") }
// Drive 512 KiB, exactly 4 MiB, 4 MiB + 1, and 8 MiB records through HTTP, processing,
// normalized references, source/artifact retrieval, and report download.
if !bytes.Equal(original, retrieved) { t.Fatal("frontend source retrieval lost bytes") }
// For bodies above 4 MiB, verify source_records.body is NULL and the envelope
// contains an artifact reference; normalized payloads above 64 KiB use source refs.
if storedInlineBodyBytes != 0 { t.Fatal("large original was copied into PostgreSQL") }
// Stop/restart API and worker after accepted report or lost delivery receipt:
// one invocation, one original, one normalized publication, unchanged usage totals.
```

- [ ] **Run** the focused integration cases with `FACTORY_INTEGRATION=1` in the existing CI Compose harness; expect the mount-isolation assertion to fail before changing deployment. Use the repository's existing integration helper/configuration, not a second harness.
- [ ] **Change Compose and document cutover.** Remove worker/common/GitHub artifact mounts and point worker receipts into each private workspace volume. Keep the existing artifact volume attached to the API so old content stays readable. Update integration queue inspection to understand both bundle and legacy file entries; replace old capture-mirror log assertions with container-byte and API metadata assertions. For deployed data, stop writers and snapshot state, retain/copy required old shared receipts into the owning worker's private root, and retain old pending envelopes together with any referenced content in API storage before restarting with new mounts. Do not delete old volumes or rewrite migrations. Document a resumable operator procedure with validation of receipt identities and queued references before removing mounts; distinguish API restart safety from permanent volume loss.
- [ ] **Document consumer access and observability.** Show actual existing source-detail/artifact-download routes from OpenAPI for payload references above 64 KiB. Explain original versus normalized data and the 16 MiB interpretation bound. Document process logs to the container collector and verify deployment collection separately; do not claim Grafana delivery/retention from local tests. Record own-parser/no-broker decisions and the common-schema follow-up.
- [ ] **Verify full delivery.** Run `go generate ./api` and confirm reproducible output; run `go vet ./...`, the repository Go verification (`scripts/ci-go.sh`), and integration verification (`scripts/ci-integration.sh`). Validate development and CI Compose configs with their required image variables. Existing DB tests must cover immutable originals, idempotence, transform failure/reprocessing/generations, summaries, commit-order publication, Temporal correlation, and SSE reconnect/slow-reader isolation. If a schema change becomes necessary, add new ordered up/down migrations and fresh-install/existing-data upgrade tests rather than editing old migrations. Record unavailable infrastructure as unverified, never a passing check.
- [ ] **Commit:** `refactor(deploy): isolate worker state from API artifacts`.

## Execution handoff

Recommended cost-conscious execution: a fresh GPT-6.1 Sol agent at medium reasoning reads `AGENTS.md`, the approved spec, and this plan, then implements tasks sequentially with focused commits and checks. Give it fresh context rather than this exploratory conversation. A separate capable reviewer checks the completed branch against the spec, emphasizing durability and mount isolation. Review findings must be resolved and reverified before completion. This is a proposed method, not authorization to start an implementer.

The more thorough alternative is a fresh implementer and reviewer for each task plus a final whole-branch review; that adds repeated context and review cost. User selects execution after reviewing this plan. Do not spawn implementation agents or change product code before that review.

## Implementation and verification record

Implementation used a fresh GPT-6.1 Sol agent at medium reasoning, followed by a separate GPT-6 Astra review. The six task commits are `e7d146a`, `9a0c312`, `72f6a80`, `c66dabf`, `ac28025`, and `ee9d810`. Final implementation/test HEAD is `ec9b2cb`.

The independent review found three Important issues, with no Critical or Minor findings: acknowledgement cleanup could strand pending delivery, corrupt bundles could block unrelated records, and early successful upload responses raced streaming hash state. Permanent regressions failed before fixes `9a233e6` and `c7bbd9b`, then passed, including race checks. The storage fix also covers inline publication after rename but before successful directory synchronization. No review finding remains unresolved.

Verification evidence:

- `scripts/ci-go.sh` passed at `e883071`, including all Go tests, PostgreSQL tests, race suites, and vet. Subsequent changes affect only test fixtures/assertions, and the affected ordinary integration package passes at `ec9b2cb`.
- The corrected `scripts/ci-integration.sh` passed with image/test sources from `d68c84e`, in 137.175 seconds. Cases covered factory recovery, process-child cleanup on container replacement, actual distinct artifact/workspace mounts, large original retrieval, and accepted report recovery after force-recreating the real coder container.
- The report case observed accepted state in the worker's private persistent volume while the API was offline, retained that mount/content across replacement, downloaded the completed report, and verified exactly one agent session.
- The final SQL assertion change in `ec9b2cb` was also executed directly against that integration database: no artifact-referenced source contained a redundant inline body (`count = 0`).
- OpenAPI generation was reproducible and both Compose configurations validated. Permission-failure regressions ran and passed on the unprivileged host; they explicitly skip under Docker UID 0, which bypasses chmod restrictions.

Implementation rulings: upload validation avoids kin-openapi's binary-body buffering only after the credential middleware authenticates the request; ordinary JSON validation stays intact. Claude response parsing uses a bounded 16 MiB stdout buffer after removing its previous dependency on the merged log archive. Static Compose tests supplied the pre-change failing isolation assertion, followed by actual runtime mount checks. Implementation stayed in the existing feature checkout; ignored execution logs were retained locally for handoff. No merge, push, live deployment migration, or external provider execution was performed.

Verification does not establish deployed Grafana/Loki delivery or retention, physical power-loss behavior, or live provider compatibility. Fresh deployments use the isolated mounts described in [storage ownership and recovery](../../operations/storage-and-recovery.md); there is no deployed legacy state to migrate. Stronger common provider payload schemas remain the agreed separate follow-up.


API database ownership was subsequently corrected: `DATABASE_URL` configures the
API service database, with history receiving the service-owned pool. Database-only
API startup is independent of history components. See the focused
[implementation and verification record](../verification/2026-10-21-api-service-database.md).


## API service connection naming follow-up

The shared caller address is now `API_SERVICE_URL` for workers, submit, and
integration clients. It replaces both `HISTORY_INGEST_URL` and `FACTORY_URL`,
without aliases. The client package owns the configuration constant. Callers
continue to read `API_SERVICE_TOKEN`; the server reads `API_TOKEN`. `PUBLIC_URL`
remains the server's advertised address, and history outbox settings/paths retain
their feature-specific meaning. The audit covered active Go configuration,
Compose, homelab, current docs/examples, and PR descriptions; old settings remain
only in explicitly historical records. Independent review found no omissions.

The configuration regression failed before the loader change, then focused
capture/client/submit/worker tests passed. Full `scripts/ci-go.sh` passed all
ordinary/race/vet checks (PostgreSQL 27.866s / 29.994s). Full
`scripts/ci-integration.sh` passed in 138.523s with the new caller URL setting,
including REST/A2A recovery, distinct storage, streaming and report replacement.
Homelab rendering/schema checks passed. No HTTP contract, authentication policy,
SQL schema, filesystem paths, workflow flags, or deployed cluster state changed.
