package briquettescli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

const rootHelp = commandOverview + `Use mr <resource> <action> --help for options.
Use mr help --man for the full manual.
`

const commandOverview = `Briquettes — start and inspect workflow executions

Usage:
  mr <resource> <action> [options]
  briquettes <resource> <action> [options]
  mr help <resource> <action>
  mr version
  mr help --man

Commands:
  profile set       Save a connection profile (default profile when unnamed)
  profile use       Select the active profile
  profile list/get  Inspect saved connections
  version           Show client and running API versions
  repository list   List configured repositories (one page)
  workflow list     List enabled workflows and their input declarations
  workflow get      Read one workflow's purpose and input schema
  execution start   Start an execution using the selected workflow's inputs
  execution list    List executions (one page)
  execution get     Read execution status and result
  execution wait    Wait for an existing execution to finish
  execution detail  Read step visits, attempts and recorded sessions
  execution cancel Request cooperative cancellation
  execution events Read a page of recorded events
  execution stream Follow recorded session output and execution state over SSE

`

const manualOverview = commandOverview + `Connection:
  mr profile set --url https://briquettes.example.com
  Profiles persist at ~/.config/briquettes/config.json on macOS and Linux.
  XDG_CONFIG_HOME overrides ~/.config.
  Override the path with MR_CONFIG. default points to localhost when unconfigured.
  Select with --profile, MR_PROFILE or profile use (in that precedence order).
  URL precedence: --url, API_SERVICE_URL, selected profile URL, localhost default.
  Set API_SERVICE_URL to the API base URL, without /api.
  Default: http://localhost:8000. Every command accepts --url to override it.
  Set API_SERVICE_TOKEN for authenticated operations. REST reads and start are
  public; cancellation and all A2A operations require the service token.
  Credentials stay on the configured origin; redirects are refused.

Workflow inputs:
  mr repository list
  mr workflow list --repository REPOSITORY
  mr workflow get --repository REPOSITORY --workflow WORKFLOW
  mr execution start --repository REPOSITORY --workflow WORKFLOW \
    --input NAME=VALUE --input OTHER=VALUE

  Input names, types, required values and defaults come from the live workflow
  API. Use --inputs-file PATH for a JSON object of strings, or - for stdin.
  Do not assume every workflow has the same inputs. Unknown inputs are rejected.

Output and automation:
  Commands print readable tables and text by default. Add --json for automation.
  Version prints client and server lines. Start prints acceptance; --wait also
  prints final status. Progress and errors go to stderr. Stream prints readable
  events; --json emits one JSON frame per line, and --raw
  preserves SSE event names, JSON data and resumable output IDs. Pages are not
  fetched automatically: pass next_cursor as --cursor to request the next page.
  Exit 0: operation succeeded, or waited execution completed (any business outcome).
  Exit 1: command/API error, or waited execution failed/canceled/timed out/terminated.
  Interrupting a wait or stream never cancels the execution.

Transports:
  REST is the default. --a2a is supported for execution start/get/wait/cancel.
  Workflow discovery and recorded session streaming use REST. A2A streaming is
  not supported by the service. Executions started through A2A can use SSE.

Use mr <resource> <action> --help for command-specific options and examples.
`

var commandHelp = map[string]string{
	"profile set": `Save a named API connection profile. The default name is default.
Stores the API URL and the name of a token environment variable, not token values.
Example: mr profile set --url https://briquettes.example.com
Named: mr profile set --profile lab --url https://briquettes.example.com --token-env MR_LAB_TOKEN`,
	"profile use": `Select the saved profile used by default for subsequent commands.
Example: mr profile use --profile lab`,
	"profile list": `List saved profiles, the active profile and the configuration file path (add --json for JSON).
Example: mr profile list`,
	"profile get": `Read one profile (add --json for JSON). Without --profile, reads the active profile.
Example: mr profile get --profile default`,
	"version": `Show client and running server release versions on two lines.
Uses the configured profile, API_SERVICE_URL or --url. Also reports source
revisions and the server's independent OpenAPI contract version. If the server
is unreachable, the client line is still printed and the command exits 1.
Example: mr version
Named connection: mr version --profile lab`,
	"repository list": `List configured repositories as a page. Use next_cursor for the next page.
Example: mr repository list --limit 20`,
	"workflow list": `List enabled workflows, descriptions and user-supplied input schemas (add --json for JSON).
Repository URL and base branch are supplied by server configuration.
Example: mr workflow list --repository briquettes-demo`,
	"workflow get": `Read a selected workflow's description and live input schema (add --json for JSON).
Inputs include type, required, description and optional default. Use these
actual declarations when constructing execution start arguments.
Example: mr workflow get --repository briquettes-demo --workflow software-change`,
	"execution start": `Start an execution after fetching and validating the selected workflow's inputs.
Supply --input NAME=VALUE repeatedly, or --inputs-file PATH (- reads stdin).
Input values may contain equals signs. Duplicate names are rejected, including
names supplied both in a file and a flag. No task-specific fields are assumed.
Use workflow get to discover names, types, descriptions, requirements and defaults.
An omitted --id asks the API to generate an execution ID. Supply a stable --id
when retrying an uncertain start to avoid duplicate executions.
Prints acceptance; --wait additionally prints final execution status.
Example: mr execution start --repository briquettes-demo --workflow software-change --inputs-file inputs.json
A2A: mr execution start --repository briquettes-demo --workflow software-change --inputs-file inputs.json --a2a --wait`,
	"execution list": `List executions as a page, optionally filtered by repository and status.
Use next_cursor from the response as --cursor to fetch the next page.
Example: mr execution list --repository briquettes-demo --status running --limit 20`,
	"execution get": `Read execution status, progress and result (add --json for JSON). Does not fetch transcripts.
Example: mr execution get --id EXECUTION
A2A: mr execution get --id EXECUTION --a2a`,
	"execution wait": `Wait for an existing execution and print its final status (add --json for JSON).
Progress goes to stderr. A completed execution exits 0 regardless of its business
outcome. Other terminal states exit 1. A timeout or interrupt stops waiting only.
Example: mr execution wait --id EXECUTION --timeout 30m`,
	"execution detail": `Read the execution's recorded step visits, attempts and sessions (add --json for JSON).
Use session and attempt IDs from this response to filter events or streaming.
Example: mr execution detail --id EXECUTION`,
	"execution cancel": `Request cooperative cancellation. Acceptance does not mean cancellation finished.
Use execution get or wait to observe the resulting state. Requires API_SERVICE_TOKEN.
Example: mr execution cancel --id EXECUTION`,
	"execution events": `Read a page of recorded output, with optional session/attempt/source/type filters.
Raw payloads are omitted by default. Use next_cursor to fetch subsequent output.
Example: mr execution events --id EXECUTION --session-id SESSION --limit 20`,
	"execution stream": `Follow the REST event stream, including execution-state snapshots and agent-output.
Prints readable events as they arrive. --json emits one JSON frame per line;
--raw prints the original SSE feed. Only agent-output frames carry resumable IDs.
State snapshots do not advance the output cursor. Heartbeats are SSE comments.
Resume strictly after the last output ID using --cursor. Reconnection is manual.
Use --session-id or --attempt-id to select recorded output; state snapshots remain
execution-wide. The stream stays open until interrupted or disconnected, even
when the execution completes. This is recorded output, not interactive attachment.
A2A streaming is unsupported; this command uses REST for executions from either transport.
Example: mr execution stream --id EXECUTION --session-id SESSION --cursor 123`,
}

func isResource(resource string) bool {
	return resource == "repository" || resource == "workflow" || resource == "execution" || resource == "profile"
}

func writeResourceHelp(out io.Writer, resource string) error {
	var text strings.Builder
	fmt.Fprintf(&text, "Usage: mr %s <action> [options]\n\nActions:\n", resource)
	var commands []string
	for command := range commandHelp {
		if strings.HasPrefix(command, resource+" ") {
			commands = append(commands, command)
		}
	}
	sort.Strings(commands)
	for _, command := range commands {
		fmt.Fprintf(&text, "  %-10s %s\n", strings.TrimPrefix(command, resource+" "), strings.SplitN(commandHelp[command], "\n", 2)[0])
	}
	fmt.Fprintf(&text, "\nUse mr %s <action> --help for details.\n", resource)
	_, err := io.WriteString(out, text.String())
	return err
}

func writeCommandHelp(out io.Writer, command, description string, flags *flag.FlagSet) error {
	var text bytes.Buffer
	summary, _, _ := strings.Cut(description, "\n")
	fmt.Fprintf(&text, "Usage: mr %s [options]\n\n%s\n\nOptions:\n", command, summary)
	flags.SetOutput(&text)
	flags.PrintDefaults()
	fmt.Fprintln(&text, "\nUse mr help --man for the full manual.")
	_, err := out.Write(text.Bytes())
	return err
}
