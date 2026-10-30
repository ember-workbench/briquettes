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

## Browser and physical-device checklist

Use a deployed HTTPS instance. Local file checks and browser emulation cannot
complete the physical-device checks. Repeat on an actual iPhone and iPad:

1. Load `/`, `/dashboard`, and a canonical execution page in a fresh browser session.
   Confirm the favicon and no failed asset requests. Inspect manifest identity
   and root scope in browser developer tools where available.
2. In Safari, open Share → Add to Home Screen (enable Open as Web App if offered).
   Confirm the crescent and Briquettes label. Also install from an execution page
   to confirm the installed entry point is `/`, rather than that execution.
3. Launch from the Home Screen. Confirm standalone display without normal Safari
   address/tab controls, correct icon cropping, dark launch background, and a
   usable initial repository selector.
4. Choose a repository, open an execution, use in-app navigation, reload, and relaunch.
   Verify details, output scrolling, follow/pause, and jump controls. Relaunch must
   remain within root app scope; the dashboard may restore normal selection.
5. Repeat in portrait and landscape. Check notches, status bar, home indicator,
   long repository names/output, and absence of unintended horizontal page scroll.
6. Open New execution, focus every input/textarea/select with the keyboard visible,
   scroll to fields and actions, submit or cancel, and dismiss the keyboard.
   Check the source dialog too. Dialogs must scroll within the visible viewport;
   device insets must not obscure controls.

Record evidence in the table below (one row per device), attach screenshots of
the Home Screen icon, standalone dashboard in both orientations, and the dialog
with keyboard, and record failures with reproduction steps. Replace pending only
after actual device testing; remove/reinstall the Home Screen app after artwork
or manifest changes to avoid stale OS-cached icons.

| Device model | OS / Safari version | HTTPS URL | Date | Install / standalone | Navigation / reload / relaunch | Portrait / landscape / insets | Dialog / keyboard / scrolling | Screenshots |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| iPhone: pending | pending | pending | pending | Not tested | Not tested | Not tested | Not tested | pending |
| iPad: pending | pending | pending | pending | Not tested | Not tested | Not tested | Not tested | pending |

Physical devices and a deployed HTTPS URL were unavailable in the implementation
environment. These acceptance checks remain open; automated checks do not claim
to verify Safari installation or real keyboard/inset behavior.

Implementation validation (2026-10-24): Go 1.27.1 dashboard/API tests and Node
22.23.4 dashboard tests passed, generated icons matched the pinned renderer, and
both mask previews were visually reviewed. Chromium emulation was attempted but
could not launch because the environment lacks `libglib-2.0.so.0`; browser layout
checks therefore also remain pending.
