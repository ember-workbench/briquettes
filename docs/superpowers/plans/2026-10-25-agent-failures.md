# Agent failure and revision exhaustion implementation plan

**Goal:** Fail executions when agents explicitly cannot proceed or configured revision visits are exhausted.

**Architecture:** Keep contract-specific JSON answers and the existing invoke callback. Add explicit `code` values for `blocked` and `failed` as well as each contract's normal outcomes. Save valid failure results before returning a non-retryable Temporal application error; receipt recovery reconstructs that error. Workflow visit exhaustion returns a distinct error, versioned to preserve replay of old histories.

**Scope agreed in conversation:** Existing successful responses remain readable, review rejection still revises, failures do not commit/push, no new routing system or Temporal state, no reviewer-CI change in this patch. Work directly on a fix branch.

## Task 1: Agent failure responses

- [x] Add failing activity tests for implementation, review, and report failure responses, saved receipt recovery, unknown codes, malformed failures, and recovery after a completion receipt write fails.
- [x] Run those tests and observe the missing behavior.
- [x] Extend schemas, contract-specific parsing and validation, prompt guidance, and receipt recovery. Require a nonblank bounded summary; failure responses need no commit title, review verdict, or report content. Normal responses keep their existing validation. Define named outcome/error constants.
- [x] Verify activity tests, including existing successful receipt and retry behavior.

## Task 2: Workflow failures

- [x] Change bounded revision tests to expect a typed visit-limit failure for review and CI rejection; verify no extra activity is invoked. Add full-workflow activity failure tests proving no downstream commit/push and non-retryable errors are not retried.
- [x] Observe failures, implement versioned limit failure with step/limit/outcome/last-result details, and preserve old completed-history replay behavior.
- [x] Update the workflow contract and execution documentation to match the new behavior.

## Verification and review

- [x] After rebase: `go test -p 1 -count=1 ./... -timeout 120s`, affected-package race checks, `go vet ./...`, and all 52 dashboard tests pass. Compose-stack-only tests retain their existing opt-in skip; no live model calls were made.
- [x] Review the diff for error preservation, malformed-response rejection, receipt failure recovery, replay compatibility, and publication prevention.

## Decisions

- `code` is additive in decoding for compatibility: absent codes retain existing success/review-verdict behavior; explicit codes are validated against the selected result contract. Newly generated answers use provider-compatible strict schemas with every field required; unused success fields are empty strings/null.
- `blocked` and `failed` always fail the activity after persistence, without graph routes. They remain application outcomes, not new Temporal statuses.
- Preserve the YAML `on_limit` value as diagnostic context, but newly executing visit exhaustion fails regardless of its name. Old workflow histories retain the prior behavior via Temporal versioning.

## Review corrections

- Strict model-facing schemas require every property and avoid root unions; failure responses use empty success fields and a nullable review verdict. See [Structured Outputs](https://developers.openai.com/api/docs/guides/structured-outputs).
- Review acceptance is persisted independently before the completion receipt so a completion-store outage cannot replace a valid failure with a later model response.
- Independent review confirmed both corrections; agent and orchestrator suites pass.
