const AGENT_OPERATION = "agent.run";
const AGENT_ACTIVITY_TYPES = new Set(["ImplementV1", "ReviewV1", "ReportV1"]);
const STORAGE_KEY = "briquettes:agent-tabs:v1";
const TERMINAL_EXECUTION_STATES = new Set([
  "completed", "failed", "canceled", "timed_out", "terminated", "continued",
]);
const FAILED_OUTCOMES = new Set(["failed", "blocked", "unavailable"]);
const SUCCESSFUL_SESSION_STATES = new Set(["accepted", "exited"]);
const FAILED_SESSION_STATES = new Set(["rejected", "failed"]);
const DEFAULT_READING = Object.freeze({ follow: true, position: null, newMessages: 0 });

function identity(value) {
  return [value.execution_id, value.step_id, value.visit, value.worker_id ?? ""];
}

function validIdentity(value) {
  return value && typeof value.execution_id === "string" && value.execution_id &&
    typeof value.step_id === "string" && value.step_id &&
    Number.isInteger(value.visit) && value.visit > 0;
}

function agentResult(result) {
  return result && typeof result === "object" && result.outcome &&
    ["exports", "summary", "commit_title", "feedback", "report"].some(field => Object.hasOwn(result, field));
}

function tabState(visit, sessions, attempts, execution, activeExecutionID, jobState) {
  const executionState = execution?.state ?? jobState;
  const terminal = TERMINAL_EXECUTION_STATES.has(executionState);
  const active = !activeExecutionID || activeExecutionID === visit.execution_id;
  if (!terminal && active && (sessions.some(session => session.state === "running") ||
    attempts.some(attempt => attempt.state === "running"))) return "running";
  // A retained checkout/commit/push result can also say outcome:completed.
  // Only graph exports or agent output fields establish agent completion.
  if (agentResult(visit.result)) {
    return FAILED_OUTCOMES.has(visit.result.outcome) ? "failed" : "completed";
  }
  if (sessions.some(session => SUCCESSFUL_SESSION_STATES.has(session.state))) return "completed";
  if (sessions.some(session => FAILED_SESSION_STATES.has(session.state))) return "failed";
  if (sessions.some(session => session.state === "canceled")) return "canceled";
  if (attempts.some(attempt => attempt.state === "completed")) return "completed";
  if (attempts.some(attempt => attempt.state === "failed")) return "failed";
  if (attempts.some(attempt => attempt.state === "canceled")) return "canceled";
  if (attempts.some(attempt => attempt.state === "timed_out")) return "timed_out";
  if (terminal) return executionState;
  if (!active && sessions.some(session => session.state === "running")) return "completed";
  return "waiting";
}

// The history query owns journey order. Definitions identify agent operations;
// they never supply a different ordering or invent visits that have not occurred.
export function buildAgentTabs(history) {
  const visits = Array.isArray(history?.visits) ? history.visits : [];
  const sessions = Array.isArray(history?.sessions) ? history.sessions : [];
  const executions = Array.isArray(history?.executions) ? history.executions : [];
  const attempts = Array.isArray(history?.attempts) ? history.attempts : [];
  const definitions = history?.job?.accepted_snapshot?.definition?.steps;
  const steps = new Map((Array.isArray(definitions) ? definitions : []).map(step => [step.id, step]));
  const executionByID = new Map(executions.map(execution => [execution.id, execution]));
  const sessionsByVisit = new Map();
  for (const session of sessions) {
    if (!validIdentity(session) || !session.id) continue;
    const key = JSON.stringify(identity(session));
    const matching = sessionsByVisit.get(key) ?? [];
    matching.push(session);
    sessionsByVisit.set(key, matching);
  }
  const attemptsByVisit = new Map();
  for (const attempt of attempts) {
    if (!validIdentity(attempt) || !AGENT_ACTIVITY_TYPES.has(attempt.activity_type)) continue;
    const key = JSON.stringify(identity(attempt));
    const matching = attemptsByVisit.get(key) ?? [];
    matching.push(attempt);
    attemptsByVisit.set(key, matching);
  }
  const tabs = [], seen = new Set(), stepCounts = new Map();
  for (const visit of visits) {
    if (!validIdentity(visit)) continue;
    const id = JSON.stringify(identity(visit));
    if (seen.has(id)) continue;
    const matching = sessionsByVisit.get(id) ?? [];
    const agentAttempts = attemptsByVisit.get(id) ?? [];
    const step = steps.get(visit.step_id);
    if (step ? step.operation !== AGENT_OPERATION : !matching.length && !agentAttempts.length) continue;
    seen.add(id);
    const number = (stepCounts.get(visit.step_id) ?? 0) + 1;
    stepCounts.set(visit.step_id, number);
    tabs.push({
      id,
      label: `${visit.step_id}-${number}`,
      executionID: visit.execution_id,
      stepID: visit.step_id,
      visit: visit.visit,
      workerID: visit.worker_id ?? "",
      sessionIDs: [...new Set(matching.map(session => session.id))],
      state: tabState(visit, matching, agentAttempts, executionByID.get(visit.execution_id), executions.at(-1)?.id, history?.job?.state),
    });
  }
  return tabs;
}

export function eventMatchesTab(event, tab) {
  if (!event || !tab || !event.session_id) return false;
  // A known session can omit correlation, but explicit conflicting identity
  // must never leak output from another execution, visit, or worker.
  for (const [field, expected] of [
    ["execution_id", tab.executionID], ["step_id", tab.stepID],
    ["visit", tab.visit], ["worker_id", tab.workerID],
  ]) {
    if (event[field] != null && event[field] !== "" && event[field] !== expected) return false;
  }
  if (tab.sessionIDs.includes(event.session_id)) return true;
  return event.execution_id === tab.executionID && event.step_id === tab.stepID && event.visit === tab.visit;
}

function readingValue(value, previous = DEFAULT_READING) {
  const result = { ...previous, position: typeof previous.position === "object" && previous.position !== null
    ? { ...previous.position } : previous.position };
  if (!value || typeof value !== "object") return result;
  if (typeof value.follow === "boolean") result.follow = value.follow;
  if (Object.hasOwn(value, "position") && value.position === null) result.position = null;
  else if (Number.isFinite(value.position) && value.position >= 0) result.position = value.position;
  else if (value.position && typeof value.position === "object" && Number.isFinite(value.position.top)) {
    result.position = {
      top: value.position.top,
      offset: Number.isFinite(value.position.offset) ? value.position.offset : 0,
      ...(typeof value.position.id === "string" && { id: value.position.id }),
    };
  }
  if (Number.isInteger(value.newMessages) && value.newMessages >= 0) result.newMessages = value.newMessages;
  return result;
}

// State remains useful when sessionStorage is disabled, full, or malformed.
// JSON tuple keys avoid collisions between repository/job/tab names.
export function createAgentTabMemory(storage) {
  const scopes = new Map();
  try {
    const saved = JSON.parse(storage?.getItem(STORAGE_KEY) ?? "null");
    if (Array.isArray(saved?.scopes)) {
      for (const entry of saved.scopes) {
        if (!Array.isArray(entry) || typeof entry[0] !== "string" || !entry[1] || typeof entry[1] !== "object") continue;
        const [key, value] = entry;
        const readings = new Map();
        if (Array.isArray(value.readings)) {
          for (const item of value.readings) {
            if (Array.isArray(item) && typeof item[0] === "string") readings.set(item[0], readingValue(item[1]));
          }
        }
        scopes.set(key, { selected: typeof value.selected === "string" ? value.selected : null, readings });
      }
    }
  } catch { /* Browser storage is optional. */ }
  const scope = (repository, job) => {
    const key = JSON.stringify([repository, job]);
    if (!scopes.has(key)) scopes.set(key, { selected: null, readings: new Map() });
    return scopes.get(key);
  };
  const persist = () => {
    try {
      storage?.setItem(STORAGE_KEY, JSON.stringify({ scopes: [...scopes].map(([key, value]) => [key, {
        selected: value.selected, readings: [...value.readings],
      }]) }));
    } catch { /* Keep the in-memory selection and reading position. */ }
  };
  return {
    selected(repository, job) { return scope(repository, job).selected; },
    select(repository, job, tabID) {
      scope(repository, job).selected = typeof tabID === "string" ? tabID : null;
      persist();
    },
    reading(repository, job, tabID) {
      return readingValue(scope(repository, job).readings.get(tabID));
    },
    setReading(repository, job, tabID, value) {
      const readings = scope(repository, job).readings;
      readings.set(tabID, readingValue(value, readings.get(tabID) ?? DEFAULT_READING));
      persist();
    },
  };
}
