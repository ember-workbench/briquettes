import {
  createState,
  validCursor,
  selectExecution,
  applyEvent,
  displayEventKey,
  mergeExecutions,
  isCurrent,
  jumpToTop,
  REFRESH_INTERVAL_MS,
  PAGE_SIZE,
  EVENT_WINDOW_LIMIT,
} from "./state.mjs";
import { buildAgentTabs, eventMatchesTab, createAgentTabMemory } from "./agent-tabs.mjs";
import { createOutputFollower } from "./follow.mjs";
import { render, renderStructured, outputFollowLabel } from "./render.mjs";
import { capturePosition, restorePosition, createReadingPositions, bindDialogViewport } from "./viewport.mjs";
import { installPullRefresh, atRefreshTop } from "./refresh.mjs";
import { inlineBytes, sourcePresentation, visibleOutput } from "./output.mjs";
import { repositoryPath, executionPath, parseRoute, loadExecutionPages, newestExecution } from "./routes.mjs";
import { validateInputs, SubmissionAttempt } from "./submission.mjs";

const state = createState(),
  root = document;
const get = (id) => root.getElementById(id);
bindDialogViewport(window.visualViewport, root.documentElement.style);
const RECONNECT_DELAY_MS = 3000;
const OUTPUT_PAGE_SIZE = 500;
const API_BASE_PATH = "/api";
const EXECUTIONS_PATH = API_BASE_PATH + "/executions";
const REPOSITORIES_PATH = API_BASE_PATH + "/repositories";
let selectionController = new AbortController(),
  discoveryController = new AbortController();
let liveStateRevision = 0;
let stream = null,
  reconnectTimer = null,
  refreshing = null,
  discovering = false;

let sourceRequest = null,
  sourceRevision = 0;
let sourceObjectURL = null;
function clearSourceDownload() {
  if (sourceObjectURL) {
    URL.revokeObjectURL(sourceObjectURL);
    sourceObjectURL = null;
  }
  get("source-download").hidden = true;
}
const actions = { selectExecution: navigate, selectAgentTab, inspectSource };
const follower = createOutputFollower(state, get("output-scroll"));
let positionedOutput = false, loadingOutput = false, readingPosition = null;
let pendingOutput = null, outputController = new AbortController(), liveDuringLoad = null;
let outputScopeSignature = "";
let storage;
try { storage = window.sessionStorage; } catch {}
const positions = createReadingPositions(storage);
const tabMemory = createAgentTabMemory(storage);
let seenOutput = new Set();
function rememberPosition() {
  if (loadingOutput) return;
  if (!state.follow) readingPosition = capturePosition(get("output-scroll"), get("entries"));
  const value = { follow: state.follow, position: readingPosition, newMessages: state.newMessages };
  if (state.selectedAgentTab) tabMemory.setReading(state.repository, state.executionId, state.selectedAgentTab, value);
  else positions.set(state.repository, state.executionId, value);
}
let paintFrame = null;
const paint = () => {
  if (paintFrame !== null) return;
  paintFrame = requestAnimationFrame(() => {
    paintFrame = null;
    const keys = visibleOutput(state).map(({ event }) => displayEventKey(event));
    if (!state.follow) state.newMessages += keys.filter(key => !seenOutput.has(key)).length;
    else state.newMessages = 0;
    seenOutput = new Set(keys);
    const changed = render(root, state, actions);
    if (!state.follow) restorePosition(get("output-scroll"), get("entries"), readingPosition);
    else if (changed) follower.update({ immediate: !positionedOutput });
    if (changed) positionedOutput = true;
  });
};
const executionAPIPath = () => EXECUTIONS_PATH + "/" + encodeURIComponent(state.executionId);

async function request(path, signal) {
  const response = await fetch(path, {
    signal,
    credentials: "omit",
    headers: { Accept: "application/json" },
  });
  if (!response.ok) {
    let message;
    try {
      message = (await response.json()).error;
    } catch {}
    throw new Error(
      `${response.status === 404 ? "Not found" : response.status === 503 ? "Unavailable" : `HTTP ${response.status}`}${message ? ": " + message : ""}`,
    );
  }
  return response.json();
}

const selectedTab = () => state.agentTabs.find(tab => tab.id === state.selectedAgentTab);
const scopeSignature = tab => tab ? JSON.stringify([tab.id, [...tab.sessionIDs].sort()]) : "";
const maxCursor = (a, b) => !a ? b || "" : !b ? a : BigInt(a) > BigInt(b) ? a : b;

// Merge one bounded HTTP page (or live window) in publication order. A late
// session page must not evict newer retry output just because it arrived last.
function mergeOutputWindow(target, incoming) {
  const snapshot = createState();
  const events = [...target.events.values(), ...incoming].filter(event => validCursor(event.cursor));
  events.sort((a, b) => BigInt(a.cursor) < BigInt(b.cursor) ? -1 : BigInt(a.cursor) > BigInt(b.cursor) ? 1 : 0);
  for (const event of events) applyEvent(snapshot, event);
  target.events = snapshot.events;
  target.omitted += snapshot.omitted;
  target.eventsVersion++;
  return snapshot.cursor;
}

function selectAgentTab(id, force = false) {
  const tab = state.agentTabs.find(item => item.id === id);
  if (!tab || (!force && id === state.selectedAgentTab)) return;
  rememberPosition();
  state.selectedAgentTab = id;
  tabMemory.select(state.repository, state.executionId, id);
  const saved = tabMemory.reading(state.repository, state.executionId, id);
  outputController.abort(); outputController = new AbortController();
  state.outputRevision++; pendingOutput = null; liveDuringLoad = null;
  outputScopeSignature = scopeSignature(tab);
  follower.reset(); positionedOutput = false;
  state.events = new Map(); state.eventsVersion++; state.outputCursor = ""; state.omitted = 0; state.outputReplayNeeded = true;
  state.follow = saved.follow; state.newMessages = saved.newMessages;
  readingPosition = saved.position; seenOutput = new Set();
  state.eventError = ""; state.outputLoading = true;
  paint(); void loadOutput(state.revision, true);
}

function applyExecutionState(detail, live = false) {
  if (detail?.execution?.execution_id !== state.executionId) return false;
  // Even an identical live snapshot supersedes an HTTP read already in flight.
  if (live) liveStateRevision++;
  const changed = JSON.stringify(state.detail) !== JSON.stringify(detail);
  const recovered = Boolean(state.detailError || state.statusError);
  state.detailError = state.statusError = "";
  if (!changed) return recovered;
  state.detail = detail;
  state.status = detail.execution;
  state.detailObservedAt = new Date().toISOString();
  mergeExecutions(state, [detail.execution]);
  syncAgentTabs();
  return true;
}

function syncAgentTabs() {
  state.agentTabs = buildAgentTabs(state.detail);
  if (!state.agentTabs.length) return;
  const preferred = state.selectedAgentTab ?? tabMemory.selected(state.repository, state.executionId);
  const tab = state.agentTabs.find(item => item.id === preferred) ?? state.agentTabs[0];
  if (state.selectedAgentTab !== tab.id || outputScopeSignature !== scopeSignature(tab))
    selectAgentTab(tab.id, true);
}

async function discover() {
  if (discovering) return;
  discovering = true;
  try {
    let cursor="";const entries=new Map(), seen=new Set();
    do {
      if(seen.has(cursor))throw new Error("Repository pagination did not advance");
      seen.add(cursor);
      const params=new URLSearchParams({limit:String(PAGE_SIZE)});
      if(cursor)params.set("cursor",cursor);
      const page=await request(REPOSITORIES_PATH+"?"+params,discoveryController.signal);
      for(const item of page.items)entries.set(item.id,item);
      cursor=page.next_cursor;
    } while(cursor);
    state.repositories=[...entries.values()];
    state.catalogLoaded=true;
    state.discoveryMessage=state.repositories.length?"":"No repositories are configured.";
    const route=parseRoute(location.pathname);
    const repository=route?.repositoryID || state.repositories[0]?.id || "";
    if(repository && !state.repositories.some(r=>r.id===repository)) {
      state.discoveryMessage="Repository is not configured.";
      state.repository=repository;
    } else if(repository) navigate(repository,route?.executionID||"","replace");
  } catch(error) {
    if(error.name!=="AbortError")state.discoveryMessage="Repository configuration "+error.message;
  } finally {discovering=false;paint();}
}

async function executionPage(start,revision,signal) {
  const repository=state.repositories.find(r=>r.id===state.repository);
  if(!repository)return {items:[],next_cursor:""};
  const params=new URLSearchParams({limit:String(PAGE_SIZE),cursor:start,repository:repository.id});
  const page=await request(EXECUTIONS_PATH+"?"+params,signal);
  if(!isCurrent(state,revision))throw new DOMException("Selection changed","AbortError");
  mergeExecutions(state,page.items);
  return page;
}

function refresh() {
  if (refreshing) return refreshing;
  const pending = refreshData();
  refreshing = pending;
  pending.finally(() => { if (refreshing === pending) refreshing = null; });
  return pending;
}
async function refreshData() {
  const revision = state.revision,
    signal = selectionController.signal,
    path = state.executionId ? executionAPIPath() : null;
  const work = [];
  if (state.repository)
    work.push(
      (async () => {
        try {
          state.listLoading=true;paint();
          await loadExecutionPages(start=>executionPage(start,revision,signal));
          if(!isCurrent(state,revision))return;
          state.listLoading=false;
          state.listMessage=state.executions.size?"":"No executions yet.";
        } catch (error) {
          if (isCurrent(state, revision) && error.name !== "AbortError")
            state.listMessage = error.message;
          if(isCurrent(state,revision))state.listLoading=false;
        }
      })(),
    );
  if (path) {
    work.push(loadOutput(revision, !stream));
    work.push(
      (async () => {
        const startedAtLiveRevision = liveStateRevision;
        try {
          const detail = await request(path + "/detail", signal);
          if (isCurrent(state, revision) && liveStateRevision === startedAtLiveRevision) {
            applyExecutionState(detail);
          }
        } catch (error) {
          if (isCurrent(state, revision) && liveStateRevision === startedAtLiveRevision && error.name !== "AbortError")
            state.detailError = "Recorded detail " + error.message;
        }
      })(),
    );
  }
  await Promise.allSettled(work);
  if (isCurrent(state, revision) && pendingOutput?.revision === revision)
    await pendingOutput.promise;
  if (isCurrent(state, revision)) {
    if(!state.executionId && !state.listMessage && state.executions.size) {
      const latest=newestExecution(state.executions.values());
      if(latest){navigate(state.repository,latest.execution_id,"replace");return;}
    }
    paint();
  }
}

function loadOutput(revision, initial = true) {
  initial = initial || state.outputReplayNeeded;
  if (pendingOutput?.revision === revision && pendingOutput.outputRevision === state.outputRevision) return pendingOutput.promise;
  const outputRevision = state.outputRevision;
  const promise = loadOutputData(revision, outputRevision, initial).finally(() => {
    if (pendingOutput?.promise === promise) pendingOutput = null;
  });
  pendingOutput = { revision, outputRevision, promise };
  return promise;
}

async function loadOutputData(revision, outputRevision, initial) {
  if (initial) { loadingOutput = true; state.outputLoading = true; liveDuringLoad = createState(); }
  const signal = outputController.signal, path = executionAPIPath(), tab = selectedTab();
  const current = () => isCurrent(state, revision) && state.outputRevision === outputRevision && !signal.aborted;
  const snapshot = createState();
  const sessions = tab ? tab.sessionIDs : [null];
  let completed = false;
  try {
    for (const session of sessions) {
      let cursor = initial ? "" : state.outputCursor;
      for (;;) {
        const params = new URLSearchParams({ include_raw: "true", limit: String(OUTPUT_PAGE_SIZE) });
        if (session) params.set("session_id", session);
        if (cursor) params.set("cursor", cursor);
        const page = await request(path + "/events?" + params, signal);
        if (!current()) return;
        const events = page.items.filter(event => event.execution_id === state.executionId && (!tab || eventMatchesTab(event, tab)));
        snapshot.cursor = maxCursor(snapshot.cursor, mergeOutputWindow(snapshot, events));
        if (!tab) state.cursor = maxCursor(state.cursor, page.next_cursor);
        if (page.items.length < OUTPUT_PAGE_SIZE) break;
        if (!page.next_cursor || page.next_cursor === cursor) throw new Error("Output pagination did not advance");
        cursor = page.next_cursor;
      }
    }
    if (!current()) return;
    if (initial) {
      if (liveDuringLoad) snapshot.cursor = maxCursor(snapshot.cursor, mergeOutputWindow(snapshot, [...liveDuringLoad.events.values()]));
      state.events = snapshot.events; state.omitted = snapshot.omitted; state.eventsVersion++;
      state.outputCursor = snapshot.cursor;
      state.outputReplayNeeded = false;
      seenOutput = new Set(visibleOutput(state).map(({ event }) => displayEventKey(event)));
    } else {
      state.outputCursor = maxCursor(state.outputCursor, mergeOutputWindow(state, [...snapshot.events.values()]));
    }
    state.eventError = ""; completed = true;
  } catch (error) {
    if (!current() || error.name === "AbortError") return;
    state.eventError = "Saved output " + error.message;
  } finally {
    if (current()) {
      if (initial) {
        // Preserve live bytes even if replay failed; a retry can still reload
        // older records without losing output that arrived during the request.
        if (!completed && liveDuringLoad)
          state.outputCursor = maxCursor(state.outputCursor, mergeOutputWindow(state, [...liveDuringLoad.events.values()]));
        loadingOutput = false; state.outputLoading = false; liveDuringLoad = null;
      }
      paint();
      if (initial && completed && !stream) connect(revision);
    }
  }
}

function applyLiveOutput(event) {
  if (liveDuringLoad) return applyEvent(liveDuringLoad, event);
  if (state.outputCursor && BigInt(event.cursor) <= BigInt(state.outputCursor)) {
    const previous = state.events.get(event.id);
    if (previous && (previous.generation > event.generation ||
      (previous.generation === event.generation && BigInt(previous.cursor) >= BigInt(event.cursor)))) return false;
    const earliest = state.events.values().next().value;
    if (state.events.size >= EVENT_WINDOW_LIMIT && earliest && BigInt(event.cursor) < BigInt(earliest.cursor)) return false;
    // Late evidence inside the retained window must be inserted by cursor,
    // rather than displacing newer output based on arrival order.
    mergeOutputWindow(state, [event]);
    return true;
  }
  return applyEvent(state, event);
}

function connect(revision) {
  if (!isCurrent(state, revision) || !state.executionId || selectionController.signal.aborted) return;
  clearTimeout(reconnectTimer);
  stream?.close();
  const params = new URLSearchParams({ include_raw: "true" });
  if (state.cursor) params.set("cursor", state.cursor);
  const current = new EventSource(executionAPIPath() + "/events/stream?" + params);
  stream = current;
  current.onopen = () => {
    if (isCurrent(state, revision) && stream === current) {
      state.connection = "Live · connected";
      state.eventError = "";
      paint();
    }
  };
  current.addEventListener("execution-state", (message) => {
    if (!isCurrent(state, revision) || stream !== current) return;
    try {
      if (applyExecutionState(JSON.parse(message.data), true)) paint();
    } catch {
      state.detailError = "Execution state could not be displayed.";
      paint();
    }
  });
  current.addEventListener("agent-output", (message) => {
    if (!isCurrent(state, revision) || stream !== current) return;
    try {
      const event = JSON.parse(message.data);
      if (event.execution_id !== state.executionId) return;
      if (!validCursor(event.cursor)) throw new Error("Invalid event cursor");
      state.cursor = maxCursor(state.cursor, event.cursor);
      const tab = selectedTab();
      if (tab && !eventMatchesTab(event, tab)) return;
      const changed = applyLiveOutput(event);
      if (!liveDuringLoad) state.outputCursor = maxCursor(state.outputCursor, event.cursor);
      if (changed && !liveDuringLoad) paint();
    } catch {
      state.eventError =
        "An event could not be displayed. Reconnect or inspect its original record.";
      paint();
    }
  });
  current.onerror = () => {
    if (!isCurrent(state, revision) || stream !== current) return;
    state.connection = "Reconnecting…";
    paint();
    // Native reconnect carries Last-Event-ID. A terminal HTTP failure closes it;
    // explicitly reopen with the last persisted cursor while collection catches up.
    if (current.readyState === EventSource.CLOSED)
      reconnectTimer = setTimeout(() => connect(revision), RECONNECT_DELAY_MS);
  };
}

function navigate(repository, executionId, updateURL = "push") {
  if (repository === state.repository && executionId === state.executionId) return;
  rememberPosition();
  const saved = positions.get(repository, executionId);
  const changedRepository = repository !== state.repository;
  selectionController.abort();
  selectionController = new AbortController();
  outputController.abort(); outputController = new AbortController();
  pendingOutput = null; liveDuringLoad = null; outputScopeSignature = "";
  stream?.close();
  stream = null;
  clearTimeout(reconnectTimer);
  sourceRequest?.abort();
  sourceRevision++;
  get("source-dialog").close();
  follower.reset();
  positionedOutput = false;
  const revision = selectExecution(state, repository, executionId);
  refreshing = null;
  state.follow = saved?.follow ?? true;
  state.newMessages = saved?.newMessages ?? 0;
  readingPosition = saved?.position ?? null;
  seenOutput = new Set();
  loadingOutput = !!executionId;
  if (changedRepository) {
    state.listMessage="";
    state.listLoading=true;
  }
  if(updateURL!==false && repository) {
    const path=executionId?executionPath(repository,executionId):repositoryPath(repository);
    if(location.pathname!==path)history[updateURL==="replace"?"replaceState":"pushState"](null,"",path);
  }
  paint();
  if (executionId) void loadOutput(revision);
  void refresh();
}

async function inspectSource(event) {
  sourceRequest?.abort();
  sourceRequest = new AbortController();
  const requestId = ++sourceRevision,
    revision = state.revision;
  const path =
    executionAPIPath() + "/source-records/" + encodeURIComponent(event.source_record_id);
  get("source-message").textContent = "Loading original…";
  get("source-content").replaceChildren();
  get("source-meta").replaceChildren();
  clearSourceDownload();
  get("source-dialog").showModal();
  try {
    const detail = await request(path, sourceRequest.signal);
    if (requestId !== sourceRevision || !isCurrent(state, revision)) return;
    const view = sourcePresentation(detail);
    get("source-message").textContent = [
      detail.processing.status,
      detail.processing.diagnostic,
      view.notice,
    ]
      .filter(Boolean)
      .join(" · ");
    for (const [label, value] of [
      ["Format", detail.record.format],
      ["Source", detail.record.source],
      ["Record", detail.record.id],
      ["Captured", detail.record.captured_at],
    ]) {
      const key = document.createElement("dt"),
        text = document.createElement("dd");
      key.textContent = label;
      text.textContent = value ?? "Unknown";
      get("source-meta").append(key, text);
    }
    if (view.kind === "structured")
      get("source-content").append(renderStructured(document, view.value));
    else if (view.kind === "text") {
      const text = document.createElement("pre");
      text.className = "source-text";
      text.textContent = view.value;
      get("source-content").append(text);
    }
    const link = get("source-download");
    if (detail.record.body.inline != null) {
      sourceObjectURL = URL.createObjectURL(
        new Blob([inlineBytes(detail.record.body.inline)], {
          type: "application/octet-stream",
        }),
      );
      link.href = sourceObjectURL;
      link.setAttribute(
        "download",
        event.source_record_id + ".bin",
      );
      link.hidden = false;
    } else if (detail.record.body.artifact) {
      link.href =
        executionAPIPath() +
        "/artifacts/" +
        encodeURIComponent(detail.record.body.artifact.id);
      link.setAttribute("download", "");
      link.hidden = false;
    }
  } catch (error) {
    if (
      requestId === sourceRevision &&
      isCurrent(state, revision) &&
      error.name !== "AbortError"
    )
      get("source-message").textContent = error.message;
  }
}

let executionSession=null, executionCatalogController=null;
const INPUT_LABELS={task_title:"Task title",task_description:"Task description",working_branch:"Working branch",issue_url:"Issue URL"};
const INPUT_ORDER=["task_title","task_description","working_branch","issue_url"];
function renderExecutionFields() {
  const workflow=executionSession?.workflows.find(w=>w.id===get("workflow-select").value);
  get("execution-inputs").replaceChildren();
  get("submit-execution").disabled=!workflow;
  get("template-context").textContent=workflow?"Template: "+workflow.template:"";
  get("workflow-description").textContent=workflow?.description??"";
  get("workflow-description").hidden=!workflow?.description;
  if(!workflow)return;
  const keys=Object.keys(workflow.inputs).sort((a,b)=>{
    const rank=key=>INPUT_ORDER.includes(key)?INPUT_ORDER.indexOf(key):INPUT_ORDER.length;
    return rank(a)-rank(b)||a.localeCompare(b);
  });
  for(const key of keys) {
    const field=workflow.inputs[key],label=document.createElement("label"),input=document.createElement(key==="task_description"?"textarea":"input");
    label.className="field";label.append(document.createTextNode((INPUT_LABELS[key]??key.replaceAll("_"," "))+(field.required?"":" · Optional")));
    input.name=key;input.dataset.workflowInput=key;input.required=field.required;
    input.value=field.default??"";
    if(input.tagName==="INPUT")input.type=field.type==="url"||field.type==="repository_url"?"url":"text";
    if(key==="task_description")input.placeholder="Describe the change you want the agents to make…";
    if(key==="working_branch")input.placeholder="feat/your-change";
    label.append(input);
    if(field.description) {
      const help=document.createElement("small");
      help.id="execution-input-help-"+keys.indexOf(key);help.className="description-help";help.textContent=field.description;
      input.setAttribute("aria-describedby",help.id);label.append(help);
    }
    get("execution-inputs").append(label);
  }
}
async function openExecutionDialog() {
  const repository=state.repositories.find(r=>r.id===state.repository);
  if(!repository)return;
  executionCatalogController?.abort();executionCatalogController=new AbortController();
  const session={repository,workflows:[],attempt:new SubmissionAttempt()};executionSession=session;
  get("execution-repository").textContent=repository.id;
  get("execution-base-branch").textContent="Base branch: "+repository.base_branch;
  get("workflow-select").replaceChildren(new Option("Loading workflows…",""));
  get("execution-inputs").replaceChildren();get("execution-error").textContent="";get("template-context").textContent="";
  get("workflow-description").textContent="";get("workflow-description").hidden=true;
  get("submit-execution").disabled=true;get("submit-execution").textContent="Start execution →";
  get("execution-dialog").showModal();
  try {
    const page=await request(REPOSITORIES_PATH+"/"+encodeURIComponent(repository.id)+"/workflows",executionCatalogController.signal);
    if(executionSession!==session || !get("execution-dialog").open)return;
    session.workflows=page.items;
    get("workflow-select").replaceChildren(...page.items.map(w=>new Option(w.id,w.id)));
    if(!page.items.length)get("execution-error").textContent="No workflows are enabled for this repository.";
    renderExecutionFields();
  } catch(error) {if(error.name!=="AbortError" && executionSession===session)get("execution-error").textContent=error.message;}
}
for(const id of ["new-execution","empty-new-execution"])get(id).onclick=()=>void openExecutionDialog();
for(const id of ["close-execution","cancel-execution"])get(id).onclick=()=>{if(!executionSession?.attempt.pending)get("execution-dialog").close();};
get("execution-dialog").addEventListener("cancel",event=>{if(executionSession?.attempt.pending)event.preventDefault();});
get("execution-dialog").addEventListener("close",()=>executionCatalogController?.abort());
get("workflow-select").onchange=renderExecutionFields;
get("execution-form").onsubmit=async event=>{
  event.preventDefault();const session=executionSession;
  if(!session || session.attempt.pending)return;
  const workflow=session.workflows.find(w=>w.id===get("workflow-select").value);
  if(!workflow)return;
  const values={};
  for(const input of get("execution-inputs").querySelectorAll("[data-workflow-input]")) {
    if(input.value!==""||workflow.inputs[input.name].required)values[input.name]=input.value;
  }
  const invalid=validateInputs(workflow.inputs,values);
  get("execution-error").textContent=invalid??"";if(invalid)return;
  get("submit-execution").disabled=true;get("submit-execution").textContent="Starting…";
  for(const id of ["close-execution","cancel-execution","workflow-select"])get(id).disabled=true;
  try {
    const accepted=await session.attempt.submit({repositoryID:session.repository.id,workflowID:workflow.id,values});
    if(!accepted)return;
    get("execution-dialog").close();
    if(state.repository===session.repository.id) {
      mergeExecutions(state,[{execution_id:accepted.execution_id,plan_id:accepted.plan_id,repository:session.repository.id,workflow:workflow.id,state:"running",started_at:new Date().toISOString()}]);
      navigate(session.repository.id,accepted.execution_id);
    } else {state.discoveryMessage="Execution "+accepted.execution_id+" started for "+session.repository.id+".";paint();}
  } catch(error) {if(executionSession===session)get("execution-error").textContent=error.message;}
  finally {
    if(executionSession===session){get("submit-execution").disabled=false;get("submit-execution").textContent="Start execution →";for(const id of ["close-execution","cancel-execution","workflow-select"])get(id).disabled=false;}
  }
};

get("repository").onchange = (event) => navigate(event.target.value, "");
get("more-repositories").onclick = () => void discover();

get("jump-top").onclick = () => {
  follower.pause();
  jumpToTop(state, get("output-scroll"));
  rememberPosition();
  paint();
};
get("jump").onclick = () => {
  state.follow = true;
  state.newMessages = 0;
  follower.update({ immediate: true });
  paint();
};
get("output-scroll").addEventListener(
  "scroll",
  () => {
    if (loadingOutput) return;
    follower.onScroll();
    if (state.follow) state.newMessages = 0;
    rememberPosition();
    get("jump").textContent = `${state.newMessages ? state.newMessages + " new messages · " : ""}↓ Jump to latest`;
    get("jump").hidden = state.follow;
    get("follow-state").textContent = outputFollowLabel(state);
  },
  { passive: true },
);
// Upward input interrupts before the browser emits the resulting scroll event.
get("output-scroll").addEventListener("wheel", (event) => {
  if (event.deltaY < 0) follower.pause();
}, { passive: true });
get("output-scroll").addEventListener("keydown", (event) => {
  if (["ArrowUp", "PageUp", "Home"].includes(event.key)) follower.pause();
});
let touchY = null;
get("output-scroll").addEventListener("touchstart", event => {
  touchY = event.touches.length === 1 ? event.touches[0].clientY : null;
}, { passive: true });
get("output-scroll").addEventListener("touchmove", event => {
  if (touchY === null || event.touches.length !== 1) return;
  const next = event.touches[0].clientY;
  if (next > touchY && get("output-scroll").scrollTop > 0) follower.pause();
  touchY = next;
}, { passive: true });
const outputResize = new ResizeObserver(() => {
  if (positionedOutput && !loadingOutput) {
    if (state.follow) follower.update({ immediate: !stream });
    else restorePosition(get("output-scroll"), get("entries"), readingPosition);
  }
});
outputResize.observe(get("entries"));
outputResize.observe(get("output-scroll"));
get("close-source").onclick = () => get("source-dialog").close();
get("source-dialog").addEventListener("close", () => {
  sourceRequest?.abort();
  sourceRevision++;
  clearSourceDownload();
});
window.addEventListener("popstate", () => {
  const route=parseRoute(location.pathname);
  if(route)navigate(route.repositoryID,route.executionID,false);
});
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) {
    void refresh();
    if (!state.repositories.length) void discover();
  }
});
setInterval(() => {
  if (!document.hidden) {
    void refresh();

  }
}, REFRESH_INTERVAL_MS);
window.addEventListener("pagehide", () => {
  rememberPosition();
  follower.reset();
  if (paintFrame !== null) cancelAnimationFrame(paintFrame);
  paintFrame = null;
  selectionController.abort();
  outputController.abort();
  discoveryController.abort();
  sourceRequest?.abort();
  clearSourceDownload();
  stream?.close();
  clearTimeout(reconnectTimer);
});
window.addEventListener("pageshow", (event) => {
  if (event.persisted) {
    selectionController = new AbortController();
    outputController = new AbortController(); pendingOutput = null;
    discoveryController = new AbortController();
    if (loadingOutput && state.executionId) void loadOutput(state.revision);
    else if (state.executionId) connect(state.revision);
    void refresh();
  }
});
installPullRefresh(get("dashboard-view"), {
  pull: (offset, dragging) => {
    const content = get("dashboard-content");
    content.style.setProperty("--refresh-offset", `${offset}px`);
    content.dataset.pulling = String(dragging);
    get("refresh-feedback").style.setProperty("--refresh-offset", `${offset}px`);
  },
  blocked: () => get("execution-dialog").open || get("source-dialog").open,
  atTop: target => atRefreshTop(target,
    [get("output-scroll"), get("executions"), get("main-view")], document.scrollingElement),
  refresh: async () => {
    rememberPosition();
    if (!state.repositories.length) await discover();
    await refresh();
    const error = [state.listMessage !== "No executions yet." ? state.listMessage : "", state.statusError, state.detailError, state.eventError, state.discoveryMessage].filter(Boolean).join(" · ");
    if (error) throw new Error(error);
  },
  feedback: (message, busy = false) => {
    get("refresh-feedback").hidden = !message;
    get("refresh-feedback").className = "refresh-feedback" + (busy ? " refreshing" : message.startsWith("Refresh failed") ? " failed" : "");
    get("refresh-message").textContent = message;
  },
});
void discover();
