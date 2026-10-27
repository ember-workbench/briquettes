# Historical implementation records

## Proposals awaiting a decision

- [Repository task workspace](specs/2026-10-25-task-workspace-proposal.md): saved
  plans (originally called tasks), To Do / Doing / Done navigation, and Details /
  Run views. Plan persistence is implemented; editing and workspace navigation
  remain future work. Includes a [standalone interactive mock](mockups/2026-10-25-task-workspace/index.html).
  The remaining workspace UI is preserved for later consideration; implementation
  is not authorized.

## Using these records

The dated files in `specs/`, `plans/`, and `verification/` record designs,
implementation steps, and test results from particular revisions. They may refer
to packages, operations, configuration, or compatibility behavior that has since
changed. Completed plans and successful live probes describe their tested
revision; they do not establish the current branch's behavior.

Use these documents for the current implementation:

- [README](../../README.md): setup, submission, deployment, and verification.
- [How briquettes works](../how-it-works.md): execution, ownership, and recovery.
- [Workflow and worker contract](../workflow-contract.md): supported configuration,
  operations, inputs, and results.
