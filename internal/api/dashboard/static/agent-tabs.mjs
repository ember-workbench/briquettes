const AGENT_TYPES = new Set(["agent.implement", "agent.review", "agent.report"]);
const STORAGE_KEY = "briquettes:agent-tabs:v1";
const DEFAULT_READING = Object.freeze({ follow: true, position: null, newMessages: 0 });

function validVisit(value) {
  return value && typeof value.id === "string" && value.id &&
    typeof value.step_id === "string" && value.step_id &&
    Number.isInteger(value.visit) && value.visit > 0;
}

export function buildAgentTabs(detail) {
  const visits = Array.isArray(detail?.visits) ? detail.visits : [];
  const sessions = Array.isArray(detail?.sessions) ? detail.sessions : [];
  const sessionsByVisit = new Map();
  for (const session of sessions) {
    if (!session.visit_id || !session.id) continue;
    const key = session.visit_id;
    const matching = sessionsByVisit.get(key) ?? [];
    matching.push(session);
    sessionsByVisit.set(key, matching);
  }
  const tabs = [], seen = new Set(), stepCounts = new Map();
  for (const visit of visits) {
    if (!validVisit(visit)) continue;
    const id = visit.id;
    if (seen.has(id)) continue;
    const matching = sessionsByVisit.get(id) ?? [];
    if (!AGENT_TYPES.has(visit.operation)) continue;
    seen.add(id);
    const number = (stepCounts.get(visit.step_id) ?? 0) + 1;
    stepCounts.set(visit.step_id, number);
    tabs.push({
      id,
      label: `${visit.step_id}-${number}`,
      visitID: visit.id,
      stepID: visit.step_id,
      visit: visit.visit,
      workerID: visit.worker_id ?? "",
      sessionIDs: [...new Set(matching.map(session => session.id))],
      state: visit.state,
    });
  }
  return tabs;
}

export function eventMatchesTab(event, tab) {
  if (!event || !tab || !event.session_id) return false;
  // A known session can omit correlation, but explicit conflicting identity
  // must never leak output from another execution, visit, or worker.
  for (const [field, expected] of [
    ["visit_id", tab.visitID], ["step_id", tab.stepID],
    ["visit", tab.visit], ["worker_id", tab.workerID],
  ]) {
    if (event[field] != null && event[field] !== "" && event[field] !== expected) return false;
  }
  if (tab.sessionIDs.includes(event.session_id)) return true;
  return event.visit_id === tab.visitID;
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
// JSON tuple keys avoid collisions between repository/execution/tab names.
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
  const scope = (repository, execution) => {
    const key = JSON.stringify([repository, execution]);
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
    selected(repository, execution) { return scope(repository, execution).selected; },
    select(repository, execution, tabID) {
      scope(repository, execution).selected = typeof tabID === "string" ? tabID : null;
      persist();
    },
    reading(repository, execution, tabID) {
      return readingValue(scope(repository, execution).readings.get(tabID));
    },
    setReading(repository, execution, tabID, value) {
      const readings = scope(repository, execution).readings;
      readings.set(tabID, readingValue(value, readings.get(tabID) ?? DEFAULT_READING));
      persist();
    },
  };
}
