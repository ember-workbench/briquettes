import test from "node:test";
import assert from "node:assert/strict";
import {
  buildAgentTabs,
  eventMatchesTab,
  createAgentTabMemory,
} from "./static/agent-tabs.mjs";

const visit = (step = "implement", number = 1, execution = "e1", worker = "coder") => ({
  execution_id: execution, step_id: step, visit: number, worker_id: worker,
});
const session = (id, state, identity = visit()) => ({ ...identity, id, state });
const history = (visits, sessions = []) => ({
  job: { state: "running", accepted_snapshot: { definition: { steps: [
    { id: "implement", operation: "agent.run", worker: "coder" },
    { id: "review", operation: "agent.run", worker: "reviewer" },
    { id: "checks", operation: "command.run", worker: "coder" },
  ] } } },
  executions: [{ id: "e1", state: "running" }], visits, sessions,
});

test("agent tabs retain chronological visits, per-step labels, and retry sessions", () => {
  const value = history([
    visit(), visit("checks"), visit("review", 1, "e1", "reviewer"),
    visit("implement", 2), visit("implement", 1, "e2"),
  ], [session("retry-2", "running"), session("retry-1", "rejected"),
    session("other-worker", "running", visit("implement", 1, "e1", "someone-else")),
    session("old-visit", "accepted", visit("implement", 2)),
  ]);
  value.executions = [{ id: "e1", state: "running" }, { id: "e2", state: "running" }];
  const tabs = buildAgentTabs(value);
  assert.deepEqual(tabs.map(tab => tab.label), ["implement-1", "review-1", "implement-2", "implement-3"]);
  assert.deepEqual(tabs[0].sessionIDs, ["retry-2", "retry-1"]);
  assert.equal(tabs[0].id, '["e1","implement",1,"coder"]');
  assert.deepEqual([tabs[3].executionID, tabs[3].stepID, tabs[3].visit, tabs[3].workerID], ["e2", "implement", 1, "coder"]);
  assert.equal(tabs[2].state, "completed");
  assert.notEqual(tabs[0].state, "running", "a replaced execution must not appear live");
  assert.equal(tabs[3].state, "waiting");
});

test("agent definition creates waiting tabs before a session begins without inventing future visits", () => {
  const tabs = buildAgentTabs(history([visit(), visit("checks")]));
  assert.deepEqual(tabs.map(tab => [tab.label, tab.state, tab.sessionIDs]), [["implement-1", "waiting", []]]);
  assert.deepEqual(buildAgentTabs(history([], [session("orphan", "running")])), []);
  assert.deepEqual(buildAgentTabs(null), []);
  assert.deepEqual(buildAgentTabs({ visits: [visit()], sessions: [] }), []);
});

test("matching session evidence identifies an agent without a definition, with exact worker and execution isolation", () => {
  const value = { visits: [visit(), visit("implement", 2), visit("implement", 1, "e2"), visit("implement", 1, "e1", "other")], sessions: [session("s1", "running")] };
  assert.deepEqual(buildAgentTabs(value).map(tab => [tab.label, tab.sessionIDs]), [["implement-1", ["s1"]]]);
  const nonAgent = history([visit("checks")], [session("stray", "running", visit("checks"))]);
  assert.deepEqual(buildAgentTabs(nonAgent), []);
});

test("visit results, session endings, retries, and terminal executions determine tab state", () => {
  for (const [result, sessions, executionState, expected] of [
    [undefined, [session("s", "running")], "running", "running"],
    [undefined, [session("one", "failed"), session("two", "running")], "running", "running"],
    [{ outcome: "completed", exports: {} }, [], "running", "completed"],
    [{ outcome: "failed", exports: {} }, [], "running", "failed"],
    [{ outcome: "blocked", summary: "blocked" }, [], "running", "failed"],
    [{ outcome: "unavailable", summary: "unavailable" }, [], "running", "failed"],
    [{ outcome: "blocked", summary: "blocked" }, [session("s", "accepted")], "running", "failed"],
    [undefined, [session("s", "accepted")], "running", "completed"],
    [undefined, [session("s", "exited")], "running", "completed"],
    [undefined, [session("s", "rejected")], "running", "failed"],
    [undefined, [session("s", "failed")], "running", "failed"],
    [undefined, [session("s", "canceled")], "running", "canceled"],
    [undefined, [session("s", "running")], "completed", "completed"],
    [undefined, [session("s", "running")], "failed", "failed"],
    [undefined, [], "canceled", "canceled"],
  ]) {
    const value = history([{ ...visit(), ...(result && { result }) }], sessions);
    value.executions[0].state = executionState;
    assert.equal(buildAgentTabs(value)[0].state, expected, JSON.stringify({ result, sessions, executionState }));
  }
});

test("mechanical checkout results cannot finish an agent tab and agent attempts supply absent-session state", () => {
  const result = { outcome: "completed", workspace: {}, candidate: {} };
  const value = history([{ ...visit(), result }], [session("active-agent", "running")]);
  assert.equal(buildAgentTabs(value)[0].state, "running");
  value.sessions = [];
  assert.equal(buildAgentTabs(value)[0].state, "waiting");
  value.attempts = [{ ...visit(), activity_type: "CheckoutV1", state: "completed", attempt: 1 }];
  assert.equal(buildAgentTabs(value)[0].state, "waiting");
  value.attempts.push({ ...visit(), activity_type: "ImplementV1", state: "running", attempt: 1 });
  assert.equal(buildAgentTabs(value)[0].state, "running");
  value.sessions = [session("previous-try", "failed")];
  assert.equal(buildAgentTabs(value)[0].state, "running", "a new running agent attempt supersedes an ended retry session");
  value.sessions = [];
  value.attempts[1].state = "completed";
  assert.equal(buildAgentTabs(value)[0].state, "completed");
  value.attempts[1].state = "failed";
  assert.equal(buildAgentTabs(value)[0].state, "failed");
  value.attempts[1].state = "running";
  value.executions[0].state = "failed";
  assert.equal(buildAgentTabs(value)[0].state, "failed");
  value.executions[0].state = "running";
  value.attempts[1].worker_id = "different-worker";
  assert.equal(buildAgentTabs(value)[0].state, "waiting");
});

test("events match known sessions first and session-bearing identity fallbacks cannot cross tabs", () => {
  const tab = buildAgentTabs(history([visit()], [session("known", "running")]))[0];
  assert.equal(eventMatchesTab({ session_id: "known" }, tab), true);
  assert.equal(eventMatchesTab({ ...visit(), session_id: "new-retry" }, tab), true);
  assert.equal(eventMatchesTab({ ...visit(), worker_id: undefined, session_id: "new-retry" }, tab), true);
  for (const event of [
    { ...visit(), session_id: undefined },
    { ...visit(), session_id: "new", execution_id: "e2" },
    { ...visit(), session_id: "known", execution_id: "e2" },
    { ...visit(), session_id: "known", visit: 2 },
    { ...visit(), session_id: "new", visit: 2 },
    { ...visit(), session_id: "new", step_id: "review" },
    { ...visit(), session_id: "new", worker_id: "other" },
    { session_id: "new", step_id: "implement", visit: 1 },
  ]) assert.equal(eventMatchesTab(event, tab), false, JSON.stringify(event));
  assert.equal(eventMatchesTab(null, tab), false);
});

test("tab memory persists selection and independent reading positions across all scopes", () => {
  const saved = new Map();
  const storage = { getItem: key => saved.get(key) ?? null, setItem: (key, value) => saved.set(key, value) };
  const memory = createAgentTabMemory(storage);
  assert.equal(memory.selected("repo", "job"), null);
  assert.deepEqual(memory.reading("repo", "job", "tab"), { follow: true, position: null, newMessages: 0 });
  memory.select("repo", "job", "tab");
  memory.setReading("repo", "job", "tab", { follow: false, position: 320, newMessages: 4 });
  memory.setReading("repo", "job", "other", { position: 90 });
  memory.select("repo", "other-job", "another-tab");
  memory.select("other-repo", "job", "different-tab");
  const restored = createAgentTabMemory(storage);
  assert.equal(restored.selected("repo", "job"), "tab");
  assert.equal(restored.selected("repo", "other-job"), "another-tab");
  assert.equal(restored.selected("other-repo", "job"), "different-tab");
  assert.deepEqual(restored.reading("repo", "job", "tab"), { follow: false, position: 320, newMessages: 4 });
  assert.deepEqual(restored.reading("repo", "job", "other"), { follow: true, position: 90, newMessages: 0 });
  assert.deepEqual(restored.reading("other-repo", "job", "tab"), { follow: true, position: null, newMessages: 0 });
  restored.setReading("repo", "job", "tab", { newMessages: 8 });
  assert.deepEqual(restored.reading("repo", "job", "tab"), { follow: false, position: 320, newMessages: 8 });
  const copy = restored.reading("repo", "job", "tab");
  copy.position = 999;
  assert.equal(restored.reading("repo", "job", "tab").position, 320);
});

test("tab memory tolerates malformed or unavailable storage and collision-prone scope names", () => {
  for (const storage of [undefined, { getItem() { throw Error("disabled"); }, setItem() { throw Error("disabled"); } }, { getItem: () => "{bad", setItem() {} }, { getItem: () => '{"scopes":null}', setItem() {} }]) {
    const memory = createAgentTabMemory(storage);
    memory.select("r", "j", "t");
    memory.setReading("r", "j", "t", { follow: false, position: 45 });
    assert.equal(memory.selected("r", "j"), "t");
    assert.equal(memory.reading("r", "j", "t").position, 45);
  }
  const memory = createAgentTabMemory();
  memory.select("a:b", "c", "x");
  memory.select("a", "b:c", "y");
  memory.select("__proto__", "constructor", "toString");
  assert.equal(memory.selected("a:b", "c"), "x");
  assert.equal(memory.selected("a", "b:c"), "y");
  assert.equal(memory.selected("__proto__", "constructor"), "toString");
});

test("tab reading memory preserves viewport anchors and isolates returned positions", () => {
  const values = new Map();
  const storage = { getItem: key => values.get(key), setItem: (key, value) => values.set(key, value) };
  const memory = createAgentTabMemory(storage);
  const position = { top: 320, id: "message-7", offset: -16 };
  memory.setReading("repo", "job", "tab", { follow: false, position });
  position.top = 900;
  const restored = createAgentTabMemory(storage);
  assert.deepEqual(restored.reading("repo", "job", "tab").position, { top: 320, id: "message-7", offset: -16 });
  const reading = restored.reading("repo", "job", "tab");
  reading.position.offset = 100;
  assert.equal(restored.reading("repo", "job", "tab").position.offset, -16);
  restored.setReading("repo", "job", "tab", { newMessages: 3 });
  assert.equal(restored.reading("repo", "job", "tab").position.top, 320);
  restored.setReading("repo", "job", "tab", { position: null });
  assert.equal(restored.reading("repo", "job", "tab").position, null);
});
