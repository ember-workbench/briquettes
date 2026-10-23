import test from "node:test";
import assert from "node:assert/strict";
import {
  createState,
  selectJob,
  applyEvent,
  mergeJobs,
  sortedJobs,
  displayEvents,
  isCurrent,
  isAtBottom,
} from "./static/state.mjs";
import { eventPresentation, visitPresentation } from "./static/render.mjs";

const event = (id, cursor, extra = {}) => ({
  id,
  cursor,
  generation: 1,
  type: "message.completed",
  payload: { item: { id, text: "hello", type: "agent_message" } },
  session_id: "s1",
  execution_id: "e1",
  ...extra,
});

test("reprocessing an earlier provider phase cannot replace completed output", () => {
  const s = createState();
  applyEvent(
    s,
    event("start", "1", {
      type: "command.started",
      source_sequence: 1,
      payload: { item: { id: "cmd", aggregated_output: "" } },
    }),
  );
  applyEvent(
    s,
    event("complete", "2", {
      type: "command.completed",
      source_sequence: 2,
      payload: { item: { id: "cmd", aggregated_output: "PASS" } },
    }),
  );
  applyEvent(
    s,
    event("start", "3", {
      type: "command.started",
      generation: 2,
      source_sequence: 1,
      payload: { item: { id: "cmd", aggregated_output: "" } },
    }),
  );
  assert.equal(displayEvents(s).length, 1);
  assert.equal(displayEvents(s)[0].payload.item.aggregated_output, "PASS");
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
  selectJob(s, "repo", "job");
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
test("selection invalidates stale callbacks and clears output but preserves same-repository jobs", () => {
  const s = createState();
  selectJob(s, "repo", "old");
  const revision = s.revision;
  mergeJobs(s, [{ id: "old" }]);
  applyEvent(s, event("a", "1"));
  selectJob(s, "repo", "new");
  assert.equal(isCurrent(s, revision), false);
  assert.equal(s.events.size, 0);
  assert.equal(s.cursor, "");
  assert.equal(s.jobs.size, 1);
  selectJob(s, "other", "new");
  assert.equal(s.jobs.size, 0);
});
test("run list replaces changed states, puts running first, sorts dates and breaks ties by ID", () => {
  const s = createState();
  mergeJobs(s, [
    { id: "z", state: "completed" },
    { id: "b", state: "completed", started_at: "2026-10-20T00:00:00Z" },
    { id: "a", state: "completed", started_at: "2026-10-20T00:00:00Z" },
    { id: "old", state: "running", started_at: "2026-10-19T00:00:00Z" },
  ]);
  assert.deepEqual(
    sortedJobs(s).map((j) => j.id),
    ["old", "a", "b", "z"],
  );
  mergeJobs(s, [
    { id: "old", state: "completed", started_at: "2026-10-19T00:00:00Z" },
  ]);
  assert.deepEqual(
    sortedJobs(s).map((j) => j.id),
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
          aggregated_output: "ok tests",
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
  assert.match(
    eventPresentation(
      event("d", "4", {
        type: "future.event",
        payload: { unrecognized: true },
      }),
    ).text,
    /unrecognized/,
  );
});
