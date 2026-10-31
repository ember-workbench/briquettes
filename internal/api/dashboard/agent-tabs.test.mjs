import test from "node:test";
import assert from "node:assert/strict";
import {
  buildAgentTabs,
  eventMatchesTab,
  createAgentTabMemory,
} from "./static/agent-tabs.mjs";

const visit = (step = "implement", number = 1, execution = "e1", worker = "coder") => ({
  id: JSON.stringify([execution, step, number, worker]), step_id: step, visit: number, worker_id: worker,
  operation: step === "checks" ? "command.execution" : step === "review" ? "agent.review" : "agent.implement", state: "waiting",
});
const session = (id, state, identity = visit()) => ({ ...identity, visit_id: identity.id, id, state });
const detail = (visits, sessions = []) => ({ visits, sessions });

test("agent tabs retain chronological visits, supplied states and retry sessions", () => {
  const value = detail([
    {...visit(),state:"completed"},visit("checks"),visit("review",1,"e1","reviewer"),
    {...visit("implement",2),state:"completed"},visit("implement",1,"e2"),
  ],[session("retry-2","running"),session("retry-1","rejected"),session("other-worker","running",visit("implement",1,"e1","someone-else"))]);
  const tabs=buildAgentTabs(value);
  assert.deepEqual(tabs.map(tab=>tab.label),["implement-1","review-1","implement-2","implement-3"]);
  assert.deepEqual(tabs[0].sessionIDs,["retry-2","retry-1"]);
  assert.equal(tabs[0].state,"completed","the client trusts application state over session evidence");
  assert.equal(tabs[3].state,"waiting");
});

test("application operation selects tabs without activity types or definitions",()=>{
  const tabs=buildAgentTabs(detail([visit(),visit("checks")]));
  assert.deepEqual(tabs.map(tab=>[tab.label,tab.state,tab.sessionIDs]),[["implement-1","waiting",[]]]);
  assert.deepEqual(buildAgentTabs(detail([],[session("orphan","running")])),[]);
  assert.deepEqual(buildAgentTabs(null),[]);
  assert.deepEqual(buildAgentTabs({visits:[{...visit(),operation:"command.execution"}],sessions:[session("s","running")]}),[]);
});

test("events match known sessions first and session-bearing identity fallbacks cannot cross tabs", () => {
  const tab = buildAgentTabs(detail([visit()], [session("known", "running")]))[0];
  assert.equal(eventMatchesTab({ session_id: "known" }, tab), true);
  assert.equal(eventMatchesTab({ ...visit(), visit_id: visit().id, session_id: "new-retry" }, tab), true);
  assert.equal(eventMatchesTab({ ...visit(), visit_id: visit().id, worker_id: undefined, session_id: "new-retry" }, tab), true);
  for (const event of [
    { ...visit(), visit_id: visit().id, session_id: undefined },
    { ...visit(), visit_id: visit().id, session_id: "new", visit_id: "other-visit" },
    { ...visit(), visit_id: visit().id, session_id: "known", visit_id: "other-visit" },
    { ...visit(), visit_id: visit().id, session_id: "known", visit: 2 },
    { ...visit(), visit_id: visit().id, session_id: "new", visit: 2 },
    { ...visit(), visit_id: visit().id, session_id: "new", step_id: "review" },
    { ...visit(), visit_id: visit().id, session_id: "new", worker_id: "other" },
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


test("report steps expose agent tabs without a contract selector", () => {
 const value = {...visit("investigate"), operation: "agent.report"};
 assert.deepEqual(buildAgentTabs(detail([value])).map(tab => tab.stepID), ["investigate"]);
});
