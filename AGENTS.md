# Coding conventions

Use named constants for shared domain/protocol values, filesystem conventions,
and operational limits. Define each constant in the package that owns its meaning
and reuse existing constants across validation, dispatch, registration, and loading.
Keep unrelated values separate even when their current literals happen to match.
Tests should use literal expected values when checking an external contract, so
changing a production constant cannot silently change the expectation too.

Leave new or changed design documents and implementation plans uncommitted until
the user has reviewed them.
