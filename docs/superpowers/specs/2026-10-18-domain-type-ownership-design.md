# Domain type ownership

The user approved moving types, constants and policy to their real owners, then
clarified that workflow definitions belong in definition and the Job submission
message belongs in the API. Remove the generic contracts package entirely.

## Final ownership

- `api`: submission request/response/status, job states, API errors, ID generation.
  The CLI reuses the API messages. Definition resolution takes the values it needs
  without depending on the API request type.
- `definition`: workflow/step/input/worker/policy models, frozen execution snapshot
  and source coordinates, YAML parsing, graph validation, input/policy resolution.
- `operations`: binding types/state and namespaces, operation field/value names,
  supported operation descriptions, typed input construction and result validation.
  These functions take operation names, bindings, or descriptions, not whole steps.
- `execution`: only shared invocation identity, identifier validation, execution
  progress, and normalized step/visit/result history. No request/configuration,
  Git, agent, PR, CI, workspace or artifact messages.
- `gitops`: candidate references, checkout/commit/push messages, operation-specific
  activity names, value validation, commit limits and Git ref conventions.
- `githubpr` and `githubci`: their messages, operation/activity names and outcomes;
  CI also owns check reports and source vocabulary.
- `agent`: agent inputs/results, local prompt context, activity/operation names,
  review outcomes, answer limits, instruction paths and validation.
- `workspace`: identity, phase derivation/validation and invocation addressing.
- `artifact`: artifact references.
- `repositoryworkflow`: workflow source directory/extension conventions.
- `harness`: structured response selectors carried by its invocation protocol.
- `orchestrator`: workflow type, queue and status-query names.

No new job or protocol-holding package. The new execution package has the single
job-runtime-model responsibility described above. API and configuration import
it as consumers. Definition imports operations, which imports domain messages;
there is no reverse operations-to-definition production dependency. Workflow code
may import domain messages but continues to perform effects only through activities.

## Constraints

Preserve JSON fields and declaration order (digests use JSON bytes), Temporal
names, error categories, operation strings, limits, workspace paths, persisted
records and recovery behavior. Update callers directly with no aliases or
forwarding packages. Keep distinct domain outcomes as separate constants even
when their current strings match. No dependency or runtime behavior changes.
Preserve and finish the pending documentation alignment. Leave all work uncommitted.

## Verification

Pin literal commit/agent payloads, the frozen snapshot JSON/digest, policy defaults
and workspace phase IDs. Run the complete Go suite, internal races, vet,
format/whitespace checks, local Markdown links, and isolated container recovery
and persisted-history replay. Review the entire uncommitted diff and new files once.
