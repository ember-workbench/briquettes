# Using the CLI

`mr` (also named `briquettes`) connects to a running Briquettes API.
To start a local server, use the [quickstart](../README.md#run-the-demo-locally).

## Install with Homebrew

```sh
brew tap ember-workbench/briquettes https://github.com/ember-workbench/briquettes
brew install --HEAD ember-workbench/briquettes/briquettes
```

The formula requires a release tag on the current main commit. If installation
reports an untagged commit, retry after the next tagged build.

Update with `brew upgrade --fetch-HEAD ember-workbench/briquettes/briquettes`.

## Connect

Local commands default to `http://localhost:8000`. For another server:

```sh
mr profile set --url https://briquettes.example.com
mr version
```

URLs should omit `/api`. Cancellation and A2A operations require
`API_SERVICE_TOKEN`, matching the server's `API_TOKEN`.
Use `mr profile --help` and command help for named connections.

## Start a demo task

Check the configured workflow and its inputs:

```sh
mr workflow get --repository briquettes-demo --workflow software-change
```

With the demo configured as in the README, submit the same task:

```sh
mr execution start --repository briquettes-demo --workflow software-change \
  --input working_branch=docs/demo-quickstart \
  --input 'task_title=Improve the equipment lending quickstart' \
  --input 'task_description=Make the README quickstart easier to follow. Verify its commands.'
```

Input names come from the selected workflow. You can also pass a JSON object
with `--inputs-file PATH`. Add `--wait` to wait for completion, or `--id ID` to
reuse a stable execution ID when retrying an uncertain submission.

## Follow an execution

Replace `EXECUTION` with the ID returned by submission:

```sh
mr execution list --repository briquettes-demo
mr execution detail --id EXECUTION
mr execution stream --id EXECUTION
mr execution wait --id EXECUTION --timeout 30m
```

Streaming follows recorded output until interrupted. Stopping a stream or wait
leaves the execution running. To request cancellation:

```sh
mr execution cancel --id EXECUTION
```

## Command reference

Use `mr --help`, `mr execution start --help`, or `mr help --man` for all
commands and options. The [generated manual](briquettes.1) covers profiles,
connection precedence, pagination, streaming cursors, and A2A.
Use `mr workflow get` for workflow-specific input help.

Add `--json` to resource commands for scripts. Progress and errors go to stderr.
Exit `0` means the command succeeded or the waited execution completed, including
business outcomes such as changes requested. Exit `1` means a command error or
an execution that failed, was canceled, timed out, or was terminated.
