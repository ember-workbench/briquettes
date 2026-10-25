# Agent failure and revision exhaustion implementation plan

**Goal:** Fail executions when agents explicitly cannot proceed or configured revision visits are exhausted.

**Architecture:** Keep contract-specific JSON answers and the existing invoke callback. Add explicit `code` values for `blocked` and `failed` as well as each contract's normal outcomes. Return a non-retryable Temporal application error before saving either accepted-answer or completion receipts for failures. A later manual retry can run the agent again. Workflow visit exhaustion returns a distinct error, versioned to preserve replay of old histories.

**Scope agreed in conversation:** Existing successful responses remain readable, review rejection still revises, failures do not commit/push, no new routing system or Temporal state, no reviewer-CI change in this patch. Work directly on a fix branch.

## Task 1: Agent failure responses

- [x] Add failing activity tests for implementation, review, and report failure responses, absence of failure receipts, unknown codes, malformed failures, and successful manual retry of the same invocation after fixing access.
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
- `blocked` and `failed` fail the activity without graph routes or failure receipts. They remain application outcomes, not new Temporal statuses. This supersedes the earlier decision to persist failures: the user requires failures to be reconsidered after fixing their cause.
- Preserve the YAML `on_limit` value as diagnostic context, but newly executing visit exhaustion fails regardless of its name. Old workflow histories retain the prior behavior via Temporal versioning.

## Review corrections

- Strict model-facing schemas require every property and avoid root unions; failure responses use empty success fields and a nullable review verdict. See [Structured Outputs](https://developers.openai.com/api/docs/guides/structured-outputs).
- Successful review acceptance is persisted independently before the completion receipt. Failure responses bypass both stores so fixing an external blocker permits a fresh attempt.
- Independent review confirmed both corrections; agent and orchestrator suites pass.

## Failure receipt correction

- User clarified that failures must not be cached: external access can be repaired before retrying the same invocation. Both accepted-answer and completion receipts now bypass explicit failures.
- Verified red/green regression for both failure codes in implementation, review, and report: failure writes no receipt; repaired manual retry runs the model and succeeds; successful replay uses the receipt.
- Full Go suite, agent/orchestrator race checks, and affected-package vet pass. Independent review found no correctness issues.
