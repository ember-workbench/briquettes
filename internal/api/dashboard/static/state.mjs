export const EVENT_WINDOW_LIMIT = 2000;
export const REFRESH_INTERVAL_MS = 5000;
export const PAGE_SIZE = 100;
const BOTTOM_TOLERANCE_PX = 4;

export function createState() {
  return {
    repository: "",
    executionId: "",
    revision: 0,
    agentTabs: [],
    selectedAgentTab: null,
    outputRevision: 0,
    outputCursor: "",
    outputLoading: false,
    outputReplayNeeded: true,
    events: new Map(),
    cursor: "",
    omitted: 0,
    executions: new Map(),
    eventsVersion: 0,
    detail: null,
    status: null,
    statusError: "",
    detailError: "",
    connection: "No execution selected",
    eventError: "",
    follow: true,
    newMessages: 0,
    repositories: [],
    catalogLoaded: false,
    listLoading: false,
    repositoryCursor: "",
    discoveryMessage: "Loading repositories…",
    listMessage: "",
    hasMoreExecutions: false,
  };
}
export function selectExecution(state, repository, executionId) {
  if (state.repository === repository && state.executionId === executionId) return state.revision;
  if (state.repository !== repository) state.executions.clear();
  Object.assign(state, {
    repository,
    executionId,
    revision: state.revision + 1,
    agentTabs: [],
    selectedAgentTab: null,
    outputRevision: state.outputRevision + 1,
    outputCursor: "",
    outputLoading: false,
    outputReplayNeeded: true,
    events: new Map(),
    cursor: "",
    omitted: 0,
    eventsVersion: state.eventsVersion + 1,
    detail: null,
    status: null,
    statusError: "",
    detailError: "",
    connection: executionId ? "Connecting…" : "No execution selected",
    eventError: "",
    follow: true,
    newMessages: 0,
  });
  return state.revision;
}
export const isCurrent = (state, revision) => state.revision === revision;
export const isAtBottom = ({ scrollHeight, clientHeight, scrollTop }) =>
  scrollHeight - clientHeight - scrollTop <= BOTTOM_TOLERANCE_PX;
export function jumpToTop(state, scroll) {
  state.follow = false;
  scroll.scrollTop = 0;
}
export const validCursor = (value) => typeof value === "string" && /^\d+$/.test(value);
export function applyEvent(state, event) {
  if (!event || !event.id || !validCursor(event.cursor)) return false;
  if (!state.cursor || BigInt(event.cursor) > BigInt(state.cursor))
    state.cursor = event.cursor;
  const previous = state.events.get(event.id);
  if (
    previous &&
    (previous.generation > event.generation ||
      (previous.generation === event.generation &&
        BigInt(previous.cursor) >= BigInt(event.cursor)))
  )
    return false;
  // A newer generation is a replacement and moves to its new publication position.
  state.events.delete(event.id);
  state.events.set(event.id, event);
  while (state.events.size > EVENT_WINDOW_LIMIT) {
    state.events.delete(state.events.keys().next().value);
    state.omitted++;
  }
  state.eventsVersion++;
  return true;
}
export function displayEventKey(event) {
  const item = event.payload?.item;
  return item?.id && event.session_id
    ? JSON.stringify([event.visit_id, event.session_id, item.id])
    : event.id;
}
export function displayEvents(state) {
  const grouped = new Map();
  for (const event of state.events.values()) {
    const item = event.payload?.item;
    const key = displayEventKey(event);
    const previous = grouped.get(key);
    // Publication order may differ from capture order after reprocessing or
    // out-of-order arrival. Merge earlier fields underneath the newest phase.
    if (previous?.payload?.item && item?.id && event.session_id) {
      const [earlier, latest] =
        (event.source_sequence ?? 0) >= (previous.source_sequence ?? 0)
          ? [previous, event]
          : [event, previous];
      grouped.set(key, {
        ...latest,
        payload: {
          ...latest.payload,
          item: { ...earlier.payload.item, ...latest.payload.item },
        },
      });
    } else grouped.set(key, event);
  }
  return [...grouped.values()].sort((a, b) =>
    BigInt(a.cursor) < BigInt(b.cursor)
      ? -1
      : BigInt(a.cursor) > BigInt(b.cursor)
        ? 1
        : 0,
  );
}
export function mergeExecutions(state, executions) {
  for (const execution of executions)
    state.executions.set(execution.execution_id, { ...state.executions.get(execution.execution_id), ...execution });
}
export function sortedExecutions(state) {
  return [...state.executions.values()].sort(
    (a, b) =>
      Number(b.state === "running") - Number(a.state === "running") ||
      (Date.parse(b.started_at) || 0) - (Date.parse(a.started_at) || 0) ||
      a.execution_id.localeCompare(b.execution_id),
  );
}
