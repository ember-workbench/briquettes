# Dashboard app identity

`internal/api/dashboard` owns the embedded UI, assets, artwork and frontend tests.
The API root mounts its handler alongside REST and A2A.
The dashboard is served entirely from Go-embedded assets. Installation adds a
standalone entry point at `/`, including when installed from an execution page. Normal
repository selection and `/repositories/{repository}/executions/{execution}` navigation remain
available. Installation does not provide offline support or a service worker.

## Artwork and generation

`static/favicon.svg` is the canonical original artwork: the dashboard's lavender
crescent on its opaque `#0d1016` background. It uses only SVG primitives, no fonts
or external artwork. The moon fits within radius 174 of the 512px canvas center,
inside the maskable safe circle (radius 204.8, 80% diameter). All icons use this
same full-bleed source; no pre-rounded Apple icons are needed.

With Node.js 22 and npm, from the repository root:

```sh
npm --prefix internal/api/dashboard/artwork ci --ignore-scripts
npm --prefix internal/api/dashboard/artwork run generate
npm --prefix internal/api/dashboard/artwork run check
go test ./internal/api/dashboard ./internal/api
node --test internal/api/dashboard/*.test.mjs
```

The lockfile pins the SVG renderer. Each PNG renders directly at its native size
(167, 180, 192, or 512 pixels), without resizing a raster intermediate. Generation
also writes `artwork/preview-circle.png` and `artwork/preview-rounded-square.png`.
Review these previews after changing the source. CI checks reproducible output;
Go tests check metadata, references, dimensions, opacity, safe area, preservation
of the moon under both masks, and public GET/HEAD delivery through the composed
handler. The existing asset map owns both explicit delivery and public access.

## Execution state and output

The dashboard consumes application execution state from
`/api/executions/{id}/detail` and the `execution-state` SSE frame. State frames
refresh status, logical visits, attempts, sessions, pending work and observation
warnings. They carry no SSE `id` and never advance the output cursor. HTTP reads
already in flight cannot overwrite a newer live snapshot, and unchanged state
preserves workflow activity nodes. The collapsed Execution state JSON view shows
the same application projection as safe text.

A selected execution has one connection to `/api/executions/{id}/events/stream`.
Only `agent-output` frames carry cursor IDs; reconnects resume output after the
cursor and receive fresh state. Agent tabs use persisted application visit IDs,
group retry sessions under the same visit, and load saved
output through session-filtered HTTP pagination. Switching tabs preserves reading
position without replacing the execution stream. Read paths consume stored visit
relationships; they do not derive IDs or create visits from progress. References
remain stable across retries, reprocessing and absent retained Temporal metadata.

Session capture uses the server-owned `capture_status`: `capturing`, `complete`
or `incomplete`. It is independent of agent lifecycle state. Only `incomplete`
adds a session capture warning; accepted or exited sessions may still be
`capturing`. Current visit highlighting uses the server's `current_visit_id`.

Agent messages retain native presentation, structured event inspection and
original source inspection/download. Browser originals contain only agent/worker
records and application visit correlation; Temporal source inspection is blocked.

See [execution state and output](../../../docs/events.md) for the public contract
and [ordering](../../../docs/events.md#ordering) for visit chronology.
