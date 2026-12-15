# Port the web workspace to Ember and Joinery

Replace the React workspace with a single Ember application built with Vite and
using Ember Workbench’s Joinery components and primitives. Briquettes’s
current styling and interactions guide the port so operators keep the same
workspace experience, and the same-origin Briquettes API, event streams, and Go
static hosting keep the migration confined to the browser application. Port the
complete workspace in one change, compare both UIs against the same fixtures,
and switch all routes in one release after the port meets the parity criteria.

[Migration plan](../../.scratch/ember-workbench-ui/spec.md)
