# Shared sandbox tools with local-tool parity

> Superseded implementation record: the injected helper was an unapproved
> architectural addition and is removed. Current behavior is documented in
> `docs/workflow-contract.md`; tools now use kagent's existing file/process APIs.

The user selected parity with the pinned kagent local tools and the names
`br_sandbox_*`, including local bash timeout behavior. Replace the previous
file/process MCP surface directly; retain sandbox request/status lifecycle tools.

## Contract

Expose `br_sandbox_read_file(file_path, offset?, limit?)`,
`br_sandbox_write_file(file_path, content)`,
`br_sandbox_edit_file(file_path, old_string, new_string, replace_all?)`,
`br_sandbox_list_files(path?)`,
`br_sandbox_grep_file(pattern, path, recursive?, ignore_case?)`, and
`br_sandbox_bash(command, description?, timeout_seconds?)`.

Use the kagent local implementation at a08cde76ad64 as the behavioral reference:
readable text, numbered source lines, exact string edits, directory listings,
Go regular-expression search, 64 KiB output capture, 2,000-character line display,
and bash's 60-second default / 600-second maximum timeout. Each call completes
its operation; no agent-visible process handles, base64, output offsets, status
polling or background-job continuation. Bash stops its command process group on completion,
timeout or cancellation. Output capture keeps draining after truncation.

Paths default to the shared repository checkout, not the agent workspace.
Existing association, open-item, readiness and expiration checks remain.
Operational limits bound request data and memory; failures remain explicit.

## Approach

Direct native MCP delegation preserves the primitive interface and cannot supply
local-tool parity. Shell-only wrappers introduce divergent regex, quoting and
edit behavior. Use a small standard-library Go helper inside the sandbox instead,
with local file/tool behavior adapted from the pinned Apache-2.0 implementation.
Build/package it with Briquettes and install it during sandbox preparation. Briquettes
transfers one private JSON request, starts one helper process and follows output
to explicit exit through kagent gRPC. Model sees one readable MCP result.

The helper owns local filesystem semantics and child-command lifetime; the kagent
adapter owns transport, bounded output collection and cancellation of its guest
process group. The application service owns sandbox association. Input is data,
not interpolated shell source. A caller cancel kills the guest process group with
a separate bounded cleanup context. Transport failures never retry mutations or
uncertain command starts. Guest timeout bounds orphan lifetime if Briquettes dies.

The packaged helper must target the sandbox OS/architecture. The current image
and sandbox are Linux on the same architecture. Deployment with heterogeneous
architectures requires selecting a matching helper explicitly, not silent fallback.

## Scope and verification

Replace authored schemas, tool registrations, old behavior tests, and current
owning guides. Keep internal lifecycle primitives needed by repository cloning.
No model changes, compaction changes, unrelated routing optimization, compatibility
mode, cluster deployment, or live model run. Deployment tool allowlists must be
updated together; homelab changes are outside this checkout's writable scope.

Test local semantics with temporary files and actual child commands; test timeout,
cancellation, nonzero exit, empty output, Unicode, ambiguous edits, symlinks,
special files, quoting and truncation. Exercise MCP through application routing and
an in-process guest gRPC server in tests/integration, without Docker or models.
Check new names and old-name removal, readable content and exact request schemas.
Run full Go tests, vet and race checks before completion.
