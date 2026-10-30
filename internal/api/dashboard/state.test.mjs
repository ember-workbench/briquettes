import test from "node:test";
import assert from "node:assert/strict";
import {
  createState,
  selectExecution,
  applyEvent,
  mergeExecutions,
  sortedExecutions,
  displayEvents,
  isCurrent,
  isAtBottom,
  jumpToTop,
} from "./static/state.mjs";
import { eventPresentation, visitPresentation } from "./static/render.mjs";
import {
  inspectedValue,
  sourcePresentation,
  visibleOutput,
} from "./static/output.mjs";

const event = (id, cursor, extra = {}) => ({
  source: "codex",
  id,
  cursor,
  generation: 1,
  type: "message.completed",
  payload: { item: { id, text: "hello", type: "agent_message" } },
  session_id: "s1",
  temporal_execution_id: "e1",
  ...extra,
});

test("jump to top pauses following without resetting saved output or selection", () => {
  const state = createState();
  selectExecution(state, "repo", "job");
  applyEvent(state, event("first", "1"));
  const revision = state.revision;
  const scroll = { scrollTop: 800 };
  jumpToTop(state, scroll);
  assert.equal(scroll.scrollTop, 0);
  assert.equal(state.follow, false);
  assert.equal(state.executionId, "job");
  assert.equal(state.revision, revision);
  assert.equal(state.cursor, "1");
  applyEvent(state, event("second", "2"));
  assert.equal(state.follow, false);
  assert.equal(state.events.size, 2);
});

test("reprocessing an earlier provider phase cannot replace completed output", () => {
  const s = createState();
  applyEvent(
    s,
    event("start", "1", {
      type: "command.started",
      source_sequence: 1,
      payload: { item: { id: "cmd", output: "" } },
    }),
  );
  applyEvent(
    s,
    event("complete", "2", {
      type: "command.completed",
      source_sequence: 2,
      payload: { item: { id: "cmd", output: "PASS" } },
    }),
  );
  applyEvent(
    s,
    event("start", "3", {
      type: "command.started",
      generation: 2,
      source_sequence: 1,
      payload: { item: { id: "cmd", output: "" } },
    }),
  );
  assert.equal(displayEvents(s).length, 1);
  assert.equal(displayEvents(s)[0].payload.item.output, "PASS");
});

test("terminal workflow progress does not style its last visit as active", () => {
  const visit = { step_id: "implement", visit: 1 };
  assert.deepEqual(
    visitPresentation({ step: "implement", visit: 1, stage: "running" }, visit),
    { current: true, icon: "◉" },
  );
  assert.deepEqual(
    visitPresentation(
      { step: "implement", visit: 1, stage: "completed" },
      visit,
    ),
    { current: false, icon: "✓" },
  );
  assert.deepEqual(
    visitPresentation({ step: "implement", visit: 1, stage: "failed" }, visit),
    { current: false, icon: "×" },
  );
});

test("resume cursor remains exact; duplicates and superseded generations do not repeat output", () => {
  const s = createState();
  selectExecution(s, "repo", "job");
  applyEvent(s, event("a", "9007199254740993"));
  applyEvent(s, event("a", "9007199254740993"));
  assert.equal(s.cursor, "9007199254740993");
  assert.equal(s.events.size, 1);
  applyEvent(
    s,
    event("a", "9007199254740994", {
      generation: 2,
      payload: { item: { id: "a", text: "replacement" } },
    }),
  );
  applyEvent(s, event("a", "9007199254740993"));
  assert.equal(s.events.get("a").generation, 2);
  assert.equal(s.cursor, "9007199254740994");
});
test("provider updates coalesce within an execution and session; unknown events remain", () => {
  const s = createState();
  applyEvent(
    s,
    event("a", "1", { payload: { item: { id: "item1", text: "starting" } } }),
  );
  applyEvent(
    s,
    event("b", "2", { payload: { item: { id: "item1", text: "done" } } }),
  );
  applyEvent(
    s,
    event("c", "3", {
      session_id: "s2",
      payload: { item: { id: "item1", text: "another session" } },
    }),
  );
  applyEvent(
    s,
    event("d", "4", { type: "future.event", payload: { odd: true } }),
  );
  const result = displayEvents(s);
  assert.equal(result.length, 3);
  assert.equal(result[0].payload.item.text, "done");
  assert.equal(result[2].type, "future.event");
});
test("retained events and their bookkeeping are bounded", () => {
  const s = createState();
  for (let i = 1; i <= 2001; i++) applyEvent(s, event(String(i), String(i)));
  assert.equal(s.events.size, 2000);
  assert.equal(s.omitted, 1);
  assert.equal(s.events.has("1"), false);
});
test("selection invalidates stale callbacks and clears output but preserves same-repository executions", () => {
  const s = createState();
  selectExecution(s, "repo", "old");
  const revision = s.revision;
  mergeExecutions(s, [{ id: "old" }]);
  applyEvent(s, event("a", "1"));
  selectExecution(s, "repo", "new");
  assert.equal(isCurrent(s, revision), false);
  assert.equal(s.events.size, 0);
  assert.equal(s.cursor, "");
  assert.equal(s.executions.size, 1);
  selectExecution(s, "other", "new");
  assert.equal(s.executions.size, 0);
});
test("execution list replaces changed states, puts running first, sorts dates and breaks ties by ID", () => {
  const s = createState();
  mergeExecutions(s, [
    {execution_id: "z", state: "completed" },
    {execution_id: "b", state: "completed", started_at: "2026-10-20T00:00:00Z" },
    {execution_id: "a", state: "completed", started_at: "2026-10-20T00:00:00Z" },
    {execution_id: "old", state: "running", started_at: "2026-10-19T00:00:00Z" },
  ]);
  assert.deepEqual(
    sortedExecutions(s).map((j) => j.execution_id),
    ["old", "a", "b", "z"],
  );
  mergeExecutions(s, [
    {execution_id: "old", state: "completed", started_at: "2026-10-19T00:00:00Z" },
  ]);
  assert.deepEqual(
    sortedExecutions(s).map((j) => j.execution_id),
    ["a", "b", "old", "z"],
  );
});
test("following tolerates rounding at the bottom and pauses when scrolled upward", () => {
  assert.equal(
    isAtBottom({ scrollHeight: 1000, clientHeight: 300, scrollTop: 699 }),
    true,
  );
  assert.equal(
    isAtBottom({ scrollHeight: 1000, clientHeight: 300, scrollTop: 600 }),
    false,
  );
});

test("Codex output exposes message text, command output and file changes", () => {
  assert.equal(eventPresentation(event("a", "1")).text, "hello");
  const command = eventPresentation(
    event("b", "2", {
      type: "command.completed",
      payload: {
        item: {
          command: "go test ./...",
          output: "ok tests",
          exit_code: 0,
        },
      },
    }),
  );
  assert.equal(command.text, "$ go test ./...\nok tests\nExit code: 0");
  assert.equal(command.kind, "command");
  const files = eventPresentation(
    event("c", "3", {
      type: "files.completed",
      payload: { item: { changes: [{ kind: "update", path: "main.go" }] } },
    }),
  );
  assert.equal(files.text, "update  main.go");
  assert.equal(
    eventPresentation(
      event("d", "4", {
        type: "future.event",
        payload: { unrecognized: true },
      }),
    ),
    null,
  );
});

test("agent output hides lifecycle/context/provider envelopes by default", () => {
  const s = createState();
  for (const [i, type] of [
    "session.started",
    "session.context",
    "execution.started",
    "activity.completed",
    "usage.reported",
    "timer.fired",
    "thread.started",
    "turn.completed",
    "session.finished",
    "future.event",
  ].entries()) {
    applyEvent(
      s,
      event("meta-" + i, String(i + 1), {
        type,
        payload: { input: { metadata: "not agent output" } },
      }),
    );
  }
  applyEvent(s, event("message", "11"));
  const visible = visibleOutput(s);
  assert.equal(visible.length, 1);
  assert.equal(visible[0].view.text, "hello");
});

test("worker saved responses never enter the agent feed", () => {
  const response = {
    summary: "Fixed the recovery path.",
    report: "Recovery tests pass.",
    commit_message: "fix: recover accepted answer",
  };
  const encoded = btoa(JSON.stringify(response));
  const finalEvent = event("response", "2", {
    source: "worker",
    type: "response.received",
    payload: { inline: encoded, size: encoded.length },
  });
  assert.equal(eventPresentation(finalEvent), null);
  const s = createState();
  applyEvent(
    s,
    event("final", "1", {
      payload: { item: { id: "final", text: JSON.stringify(response) } },
    }),
  );
  applyEvent(s, finalEvent);
  assert.equal(visibleOutput(s).length, 1);
});

test("inspection decodes known transport wrappers without guessing at arbitrary strings", () => {
  const body = { summary: "Finished ✓" };
  const encoded = Buffer.from(JSON.stringify(body)).toString("base64");
  const decoded = inspectedValue({
    body: { inline: encoded, size: 20 },
    provider: { metadata: { encoding: btoa("json/plain") }, data: encoded },
    sha: "YWJjZA==",
  });
  assert.deepEqual(decoded.body.inline, body);
  assert.deepEqual(decoded.provider.data, body);
  assert.equal(decoded.provider.metadata.encoding, "json/plain");
  assert.equal(decoded.sha, "YWJjZA==");
});

test("source inspection formats JSON and uses the decoded Temporal event instead of protobuf bytes", () => {
  const jsonRecord = {
    record: {
      format: "response.received",
      format_version: "1",
      body: { inline: btoa('{"summary":"Readable result"}'), size: 29 },
    },
    processing: { status: "processed" },
  };
  const jsonView = sourcePresentation(jsonRecord, {});
  assert.equal(jsonView.kind, "structured");
  assert.deepEqual(jsonView.value, { summary: "Readable result" });
  const binaryRecord = {
    record: {
      format: "temporal.history",
      format_version: "1",
      body: { inline: "CAESAwD/", size: 6 },
    },
    processing: { status: "processed" },
  };
  const provider = {
    eventType: "EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED",
    result: {
      payloads: [
        {
          metadata: { encoding: btoa("json/plain") },
          data: btoa('{"outcome":"approved"}'),
        },
      ],
    },
  };
  const view = sourcePresentation(binaryRecord, { payload: { provider } });
  assert.equal(view.kind, "structured");
  assert.equal(view.value.result.payloads[0].data.outcome, "approved");
  assert.match(view.notice, /protobuf/);
  assert.equal(sourcePresentation(binaryRecord, {}).kind, "binary");
});

test("binary or invalid text originals produce an explanation rather than replacement characters", () => {
  const view = sourcePresentation(
    { record: { format: "unknown", body: { inline: "/wAB", size: 3 } } },
    {},
  );
  assert.equal(view.kind, "binary");
  assert.doesNotMatch(JSON.stringify(view), /�/);
  assert.equal(
    eventPresentation(
      event("broken", "1", {
        source: "worker",
        type: "output.chunk",
        payload: { encoding: "base64", data: "/wAB" },
      }),
    ),
    null,
  );
});

test("agent feed excludes every scheduler and worker source even if its type resembles agent text", () => {
  const s = createState();
  applyEvent(s, event("agent", "1"));
  applyEvent(s, event("worker", "2", { source: "worker" }));
  applyEvent(s, event("scheduler", "3", { source: "scheduler" }));
  assert.deepEqual(
    visibleOutput(s).map((row) => row.event.id),
    ["agent"],
  );
});

test("captured input prompt is shown without the schema and worker context envelope", () => {
  const prompt = event("prompt", "1", {
    source: "worker",
    type: "session.context",
    payload: {
      prompt: "Implement the requested change.",
      schema: { internal: "schema" },
      context: { internal: "worker context" },
    },
  });
  assert.deepEqual(eventPresentation(prompt), {
    label: "Prompt",
    text: "Implement the requested change.",
    kind: "prompt",
  });
  assert.equal(eventPresentation({ ...prompt, payload: { schema: {} } }), null);
  const s = createState();
  applyEvent(s, prompt);
  applyEvent(s, event("agent", "2"));
  assert.deepEqual(
    visibleOutput(s).map((row) => row.view.label),
    ["Prompt", "Agent"],
  );
});

test("oversized captured agent output and prompts remain inspectable in the feed", () => {
  const s = createState();
  applyEvent(
    s,
    event("prompt", "1", {
      source: "worker",
      type: "session.context",
      source_record_id: "prompt-record",
      payload: { source_record_id: "prompt-record" },
    }),
  );
  applyEvent(
    s,
    event("message", "2", {
      source_record_id: "message-record",
      payload: { source_record_id: "message-record" },
    }),
  );
  const output = visibleOutput(s);
  assert.equal(output.length, 2);
  assert.equal(output[0].view.label, "Prompt");
  assert.match(output[0].view.text, /Inspect original/);
  assert.equal(output[1].event.source_record_id, "message-record");
  assert.match(output[1].view.text, /Inspect original/);
});

test('partial detail updates preserve previously loaded execution metadata', () => {
  const state = createState();
  mergeExecutions(state, [{execution_id:'execution',state:'running',started_at:'2026-10-25T12:00:00Z',accepted_snapshot:{inputs:{task_title:'Configure agents'}}}]);
  mergeExecutions(state, [{execution_id:'execution',state:'completed'}]);
  assert.equal(state.executions.get('execution').state,'completed');
  assert.equal(state.executions.get('execution').accepted_snapshot.inputs.task_title,'Configure agents');
  assert.equal(state.executions.get('execution').started_at,'2026-10-25T12:00:00Z');
});
