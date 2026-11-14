# kagent v1.0.0 structured output contract

Researched 2026-11-14 against official release documentation and a shallow checkout of tag `v1.0.0`, commit `a08cde76ad6482dd758a4220b14213d79185ac30`. Product code was not changed; no cluster or provider calls were run. Links below pin source to that release. The `/latest/` documentation currently identifies itself as 1.0.x and explicitly uses CLI 1.0.0; older `/1.x/` pages describe alpha behavior and should not establish the release contract. [Release guide](https://kagent.dev/docs/kagent/latest/agents/structured-output/)

## Decisive constraint

**kagent's built-in, validated JSON Schema terminal-result feature works only with the `kagent` harness running its Go ADK engine. Selecting the `codex`, `claude`, or `byo` harness while setting a schema fails revision compilation.** This is a compiler restriction, not simply missing documentation or a model-provider limitation. The compiler resolves the root schema and rejects every harness type except `HarnessTypeKagent`. [Pinned compiler, lines 328–335](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/compiler.go#L328), [official harness comparison](https://kagent.dev/docs/kagent/latest/agents/agent-harness/#tool-and-skill-support)

| Harness | Execution engine | kagent template schema contract |
| --- | --- | --- |
| `kagent` | Built-in Go ADK agent loop | Supported |
| `codex` | Codex's own agent loop | Rejected at compilation |
| `claude` | Claude's own agent loop | Rejected at compilation |
| `byo` | Custom image implementing the A2A contract | Rejected at compilation |

The distinction is between the **harness** and its **model provider**. Using an Anthropic model inside the kagent Go engine supports the schema feature; selecting the Claude harness does not. A custom BYO image could implement its own typed result and validation, but that would be an application/runtime contract, not this kagent template feature. [Pinned architecture](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/structured-output.md), [provider adapters](https://github.com/kagent-dev/kagent/tree/v1.0.0/go/adk/pkg/models)

## Where the contract lives

Set either `AgentTemplate.spec.outputSchema` inline or `outputSchemaFrom` referencing JSON in a same-namespace ConfigMap. These fields also exist in `Agent.spec.template.inline`. The fields are mutually exclusive. `outputSchemaStrict` is separate and defaults false. These are template/revision settings, **not per-invocation A2A schema options**. The compiler resolves and normalizes JSON, hashes the canonical bytes with SHA-256, and places the result in the prepared revision. [Pinned API types](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/api/v1alpha3/agenttemplate_types.go#L189), [resolution and hashing](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/outputschema.go#L91), [configuration placement](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/structured-output.md)

The root agent owns the contract. Child templates do not inherit it, and a child's own schema does not become active merely by binding it as a local subagent. It applies if that child template is independently compiled as a root. The runtime explicitly checks the event author against the root name. [Compiler](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/compiler.go#L328), [runtime transform](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/a2a/executor.go#L147)

Sessions remain on their original immutable revision, including its schema. A schema update requires a new session to use the new contract. Failed compilation does not necessarily disable an already-ready agent: new sessions can still use its last successful revision. Callers needing a particular contract should check the actual revision/digest rather than assuming a successful configuration apply changed the session. [Official revision and failure behavior](https://kagent.dev/docs/kagent/latest/agents/structured-output/#troubleshooting)

## A2A result encoding and failure behavior

The valid final answer replaces the result artifact's parts with exactly one structured part. Its `data` contains the decoded JSON value; `mediaType` is `application/json`; metadata key `kagent.dev/a2a/output-schema-sha256` identifies the canonical schema. It is not a JSON string embedded in a text part. The generated agent card advertises JSON output. [Part construction](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/api/a2a/structured_output.go#L13), [artifact transformation](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/a2a/executor.go#L161), [card contract test](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/compiler_test.go#L403)

```json
{
  "data": {"status": "completed", "pullRequestUrl": "https://example.invalid/pr/1"},
  "mediaType": "application/json",
  "metadata": {"kagent.dev/a2a/output-schema-sha256": "<canonical-schema-digest>"}
}
```

The runtime suppresses partial root-answer fragments, parses the final text when ADK has not supplied a parsed value, and validates the complete value before emitting the structured artifact. Tool/subagent events, progress and human-input requests retain their normal representations. A consumer should require both the structured-result signature and successful task completion; ordinary `DataPart`s are not automatically terminal results. [Executor conversion and validation](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/a2a/executor.go#L133), [signature recognition](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/api/a2a/structured_output.go#L22)

Invalid JSON, nonconforming output, missing results and abnormal completion fail the task; there is no text fallback and no automatic schema repair/retry in the inspected executor. Errors use `output_validation_failed:` with generic causes rather than including invalid output. The executor also changes a would-be completed task to failed if it never emitted a structured result. Input-required pauses are not treated as final schema results. [Validation paths](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/a2a/executor.go#L147), [completion guard](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/a2a/executor.go#L327)

Two documentation caveats matter: a `Shared` child can answer as text but fail the root-result guard, and Gemini's `set_model_response` arguments can reach callers as tool events before final validation. Therefore “invalid output is never visible anywhere in the stream” is too strong. [Official root/subagent and validation caveats](https://kagent.dev/docs/kagent/latest/agents/structured-output/#agents-as-tools)

## Schema and provider limits

The root must declare `type: object`. The portable profile permits basic JSON types and type lists, objects/arrays, `properties`, `required`, `additionalProperties`, `items`, `enum`, `const`, `anyOf`, descriptive fields, and nonrecursive `#/$defs/...` references. It also permits supported string formats and RE2 patterns. Unsupported keywords such as numeric bounds, `oneOf`, conditional schemas and external references are rejected rather than silently ignored. Schema input is capped at 64 KiB; conversion at depth 32 and 1,000 expanded nodes. [Pinned profile and byte limit](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/core/internal/translator/outputschema.go#L20), [conversion limits](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/outputschema/convert.go#L15)

Generation constraints vary by provider; final validation remains active. `format` is an annotation and is not enforced by the final validator. `outputSchemaStrict` asks supported OpenAI-compatible adapters to constrain generation and introduces stricter compile-time rules; it does not enable the feature on Codex/Claude harnesses. [Pinned provider and strict-mode explanation](https://github.com/kagent-dev/kagent/blob/v1.0.0/docs/architecture/structured-output.md#strict-mode), [OpenAI request construction](https://github.com/kagent-dev/kagent/blob/v1.0.0/go/adk/pkg/models/openai_responses.go#L46)

## Implication for Briquettes

Inference: a thin flow orchestrator can consume this typed terminal artifact when using the kagent Go engine, while letting the root agent run its coding, review and Git tools. However, “use the native Codex/Claude coding harness and attach kagent's schema to every flow invocation” is not supported by v1.0.0. Those harnesses require an independently designed result-reporting/validation mechanism, or a runtime change. A fixed schema per agent revision is a better fit than dynamically changing the schema on each turn; separate agent templates or a shared result envelope can represent different flow outcomes.

Unverified operational questions: actual provider compatibility for the chosen model, whether a particular coding workflow completes reliably, and the behavior of any custom image or custom result-reporting mechanism. This research inspected source and documentation rather than demonstrating a deployment.
