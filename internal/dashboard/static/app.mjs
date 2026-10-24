import {
  createState,
  selectJob,
  applyEvent,
  displayEventKey,
  mergeJobs,
  isCurrent,
  jumpToTop,
  REFRESH_INTERVAL_MS,
  PAGE_SIZE,
} from "./state.mjs";
import { createOutputFollower } from "./follow.mjs";
import { render, renderStructured } from "./render.mjs";
import { capturePosition, restorePosition, createReadingPositions, bindDialogViewport } from "./viewport.mjs";
import { installPullRefresh } from "./refresh.mjs";
import { inlineBytes, sourcePresentation, visibleOutput } from "./output.mjs";
import { repositoryPath, runPath, parseRoute, loadRunPages, newestJob } from "./routes.mjs";
import { validateInputs, SubmissionAttempt } from "./submission.mjs";

const state = createState(),
  root = document;
const get = (id) => root.getElementById(id);
bindDialogViewport(window.visualViewport, root.documentElement.style);
const RECONNECT_DELAY_MS = 3000;
const OUTPUT_PAGE_SIZE = 500;
const API_BASE_PATH = "/api";
const JOBS_PATH = API_BASE_PATH + "/jobs";
const REPOSITORIES_PATH = API_BASE_PATH + "/repositories";
let selectionController = new AbortController(),
  discoveryController = new AbortController();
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
const actions = { selectJob: navigate, inspectSource };
const follower = createOutputFollower(state, get("output-scroll"));
let positionedOutput = false, loadingOutput = false, readingPosition = null;
let pendingOutput = null;
let storage;
try { storage = window.sessionStorage; } catch {}
const positions = createReadingPositions(storage);
let seenOutput = new Set();
function rememberPosition() {
  if (loadingOutput) return;
  if (!state.follow) readingPosition = capturePosition(get("output-scroll"), get("entries"));
  positions.set(state.repository, state.jobId, { follow: state.follow, position: readingPosition, newMessages: state.newMessages });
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
const jobPath = () => JOBS_PATH + "/" + encodeURIComponent(state.jobId);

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
    } else if(repository) navigate(repository,route?.jobID||"","replace");
  } catch(error) {
    if(error.name!=="AbortError")state.discoveryMessage="Repository configuration "+error.message;
  } finally {discovering=false;paint();}
}

async function jobPage(start,revision,signal) {
  const repository=state.repositories.find(r=>r.id===state.repository);
  if(!repository)return {items:[],next_cursor:""};
  const params=new URLSearchParams({limit:String(PAGE_SIZE),cursor:start,repository:repository.url});
  const page=await request(JOBS_PATH+"?"+params,signal);
  if(!isCurrent(state,revision))throw new DOMException("Selection changed","AbortError");
  mergeJobs(state,page.items);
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
    path = state.jobId ? jobPath() : null;
  const work = [];
  if (state.repository)
    work.push(
      (async () => {
        try {
          state.listLoading=true;paint();
          await loadRunPages(start=>jobPage(start,revision,signal));
          if(!isCurrent(state,revision))return;
          state.listLoading=false;
          state.listMessage=state.jobs.size?"":"No runs yet.";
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
        try {
          const status = await request(path, signal);
          if (isCurrent(state, revision)) {
            state.status = status;
            state.statusError = "";
          }
        } catch (error) {
          if (isCurrent(state, revision) && error.name !== "AbortError")
            state.statusError = "Live Temporal status " + error.message;
        }
      })(),
    );
    work.push(
      (async () => {
        try {
          const history = await request(path + "/history", signal);
          if (isCurrent(state, revision)) {
            state.history = history;
            state.historyObservedAt = new Date().toISOString();
            state.historyError = "";
            mergeJobs(state, [history.job]);
          }
        } catch (error) {
          if (isCurrent(state, revision) && error.name !== "AbortError")
            state.historyError = "Recorded history " + error.message;
        }
      })(),
    );
  }
  await Promise.allSettled(work);
  if (isCurrent(state, revision)) {
    if(!state.jobId && !state.listMessage && state.jobs.size) {
      const latest=newestJob(state.jobs.values());
      if(latest){navigate(state.repository,latest.id,"replace");return;}
    }
    paint();
  }
}

function loadOutput(revision, initial = true) {
  if (pendingOutput?.revision === revision) return pendingOutput.promise;
  const promise = loadOutputData(revision, initial).finally(() => {
    if (pendingOutput?.promise === promise) pendingOutput = null;
  });
  pendingOutput = { revision, promise };
  return promise;
}

async function loadOutputData(revision, initial) {
  if (initial) loadingOutput = true;
  const signal = selectionController.signal, path = jobPath();
  // Stage initial pages in a bounded event window; only publish once replay is complete.
  // Subsequent refreshes merge by ID/cursor without disrupting the healthy stream.
  const snapshot = initial ? createState() : state;
  let completed = false;
  try {
    let cursor = initial ? "" : state.cursor;
    for (;;) {
      const params = new URLSearchParams({ include_raw: "true", limit: String(OUTPUT_PAGE_SIZE) });
      if (cursor) params.set("cursor", cursor);
      const page = await request(path + "/events?" + params, signal);
      if (!isCurrent(state, revision)) return;
      for (const event of page.items) if (event.job_id === state.jobId) applyEvent(snapshot, event);
      if (page.items.length < OUTPUT_PAGE_SIZE) break;
      if (!page.next_cursor || page.next_cursor === cursor) throw new Error("Output pagination did not advance");
      cursor = page.next_cursor;
    }
    completed = true;
    state.eventError = "";
    if (initial) {
      state.events = snapshot.events;
      state.cursor = snapshot.cursor;
      state.omitted = snapshot.omitted;
      state.eventsVersion++;
      seenOutput = new Set(visibleOutput(state).map(({ event }) => displayEventKey(event)));
    }
  } catch (error) {
    if (!isCurrent(state, revision) || error.name === "AbortError") return;
    state.eventError = "Saved output " + error.message;
  } finally {
    if (isCurrent(state, revision) && !signal.aborted) {
      if (initial) loadingOutput = false;
      paint();
      if (initial && completed) connect(revision);
    }
  }
}

function connect(revision) {
  if (!isCurrent(state, revision) || !state.jobId || selectionController.signal.aborted) return;
  clearTimeout(reconnectTimer);
  stream?.close();
  const params = new URLSearchParams({ include_raw: "true" });
  if (state.cursor) params.set("cursor", state.cursor);
  const current = new EventSource(jobPath() + "/events/stream?" + params);
  stream = current;
  current.onopen = () => {
    if (isCurrent(state, revision) && stream === current) {
      state.connection = "Live · connected";
      state.eventError = "";
      paint();
    }
  };
  current.addEventListener("history", (message) => {
    if (!isCurrent(state, revision) || stream !== current) return;
    try {
      const event = JSON.parse(message.data);
      if (event.job_id !== state.jobId) return;
      const changed = applyEvent(state, event);
      if (changed) paint();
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

function navigate(repository, jobId, updateURL = "push") {
  if (repository === state.repository && jobId === state.jobId) return;
  rememberPosition();
  const saved = positions.get(repository, jobId);
  const changedRepository = repository !== state.repository;
  selectionController.abort();
  selectionController = new AbortController();
  stream?.close();
  stream = null;
  clearTimeout(reconnectTimer);
  sourceRequest?.abort();
  sourceRevision++;
  get("source-dialog").close();
  follower.reset();
  positionedOutput = false;
  const revision = selectJob(state, repository, jobId);
  refreshing = null;
  state.follow = saved?.follow ?? true;
  state.newMessages = saved?.newMessages ?? 0;
  readingPosition = saved?.position ?? null;
  seenOutput = new Set();
  loadingOutput = !!jobId;
  if (changedRepository) {
    state.listMessage="";
    state.listLoading=true;
  }
  if(updateURL!==false && repository) {
    const path=jobId?runPath(repository,jobId):repositoryPath(repository);
    if(location.pathname!==path)history[updateURL==="replace"?"replaceState":"pushState"](null,"",path);
  }
  paint();
  if (jobId) void loadOutput(revision);
  void refresh();
}

async function inspectSource(event) {
  sourceRequest?.abort();
  sourceRequest = new AbortController();
  const requestId = ++sourceRevision,
    revision = state.revision;
  const path =
    jobPath() + "/source-records/" + encodeURIComponent(event.source_record_id);
  get("source-message").textContent = "Loading original…";
  get("source-content").replaceChildren();
  get("source-meta").replaceChildren();
  clearSourceDownload();
  get("source-dialog").showModal();
  try {
    const detail = await request(path, sourceRequest.signal);
    if (requestId !== sourceRevision || !isCurrent(state, revision)) return;
    const view = sourcePresentation(detail, event);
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
        event.source_record_id +
          (detail.record.format === "temporal.history" ? ".pb" : ".bin"),
      );
      link.hidden = false;
    } else if (detail.record.body.artifact) {
      link.href =
        jobPath() +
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

let runSession=null, runCatalogController=null;
const INPUT_LABELS={task_title:"Task title",task_description:"Task description",working_branch:"Working branch",issue_url:"Issue URL"};
const INPUT_ORDER=["task_title","task_description","working_branch","issue_url"];
function renderRunFields() {
  const workflow=runSession?.workflows.find(w=>w.id===get("workflow-select").value);
  get("run-inputs").replaceChildren();
  get("submit-run").disabled=!workflow;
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
      help.id="run-input-help-"+keys.indexOf(key);help.className="description-help";help.textContent=field.description;
      input.setAttribute("aria-describedby",help.id);label.append(help);
    }
    get("run-inputs").append(label);
  }
}
async function openRunDialog() {
  const repository=state.repositories.find(r=>r.id===state.repository);
  if(!repository)return;
  runCatalogController?.abort();runCatalogController=new AbortController();
  const session={repository,workflows:[],attempt:new SubmissionAttempt()};runSession=session;
  get("run-repository").textContent=repository.id;
  get("run-base-branch").textContent="Base branch: "+repository.base_branch;
  get("workflow-select").replaceChildren(new Option("Loading workflows…",""));
  get("run-inputs").replaceChildren();get("run-error").textContent="";get("template-context").textContent="";
  get("workflow-description").textContent="";get("workflow-description").hidden=true;
  get("submit-run").disabled=true;get("submit-run").textContent="Start run →";
  get("run-dialog").showModal();
  try {
    const page=await request(REPOSITORIES_PATH+"/"+encodeURIComponent(repository.id)+"/workflows",runCatalogController.signal);
    if(runSession!==session || !get("run-dialog").open)return;
    session.workflows=page.items;
    get("workflow-select").replaceChildren(...page.items.map(w=>new Option(w.id,w.id)));
    if(!page.items.length)get("run-error").textContent="No workflows are enabled for this repository.";
    renderRunFields();
  } catch(error) {if(error.name!=="AbortError" && runSession===session)get("run-error").textContent=error.message;}
}
for(const id of ["new-run","empty-new-run"])get(id).onclick=()=>void openRunDialog();
for(const id of ["close-run","cancel-run"])get(id).onclick=()=>{if(!runSession?.attempt.pending)get("run-dialog").close();};
get("run-dialog").addEventListener("cancel",event=>{if(runSession?.attempt.pending)event.preventDefault();});
get("run-dialog").addEventListener("close",()=>runCatalogController?.abort());
get("workflow-select").onchange=renderRunFields;
get("run-form").onsubmit=async event=>{
  event.preventDefault();const session=runSession;
  if(!session || session.attempt.pending)return;
  const workflow=session.workflows.find(w=>w.id===get("workflow-select").value);
  if(!workflow)return;
  const values={};
  for(const input of get("run-inputs").querySelectorAll("[data-workflow-input]")) {
    if(input.value!==""||workflow.inputs[input.name].required)values[input.name]=input.value;
  }
  const invalid=validateInputs(workflow.inputs,values);
  get("run-error").textContent=invalid??"";if(invalid)return;
  get("submit-run").disabled=true;get("submit-run").textContent="Starting…";
  for(const id of ["close-run","cancel-run","workflow-select"])get(id).disabled=true;
  try {
    const accepted=await session.attempt.submit({repositoryID:session.repository.id,workflowID:workflow.id,values});
    if(!accepted)return;
    get("run-dialog").close();
    if(state.repository===session.repository.id) {
      mergeJobs(state,[{id:accepted.job_id,repository:session.repository.url,workflow:workflow.id,state:"running",started_at:new Date().toISOString()}]);
      navigate(session.repository.id,accepted.job_id);
    } else {state.discoveryMessage="Run "+accepted.job_id+" started for "+session.repository.id+".";paint();}
  } catch(error) {if(runSession===session)get("run-error").textContent=error.message;}
  finally {
    if(runSession===session){get("submit-run").disabled=false;get("submit-run").textContent="Start run →";for(const id of ["close-run","cancel-run","workflow-select"])get(id).disabled=false;}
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
    get("follow-state").textContent = state.omitted
      ? `${state.omitted} earlier events omitted · retained window only`
      : state.follow
        ? "Following latest output"
        : "Auto-scroll paused";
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
  if(route)navigate(route.repositoryID,route.jobID,false);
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
  discoveryController.abort();
  sourceRequest?.abort();
  clearSourceDownload();
  stream?.close();
  clearTimeout(reconnectTimer);
});
window.addEventListener("pageshow", (event) => {
  if (event.persisted) {
    selectionController = new AbortController();
    discoveryController = new AbortController();
    if (loadingOutput && state.jobId) void loadOutput(state.revision);
    else if (state.jobId) connect(state.revision);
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
  blocked: () => get("run-dialog").open || get("source-dialog").open,
  atTop: target => {
    // A nested terminal/list owns its gesture even when the mobile page itself
    // has scrolled down. Otherwise use the outer page's scrolling boundary.
    const scrollers = [get("output-scroll"), get("runs"), get("main-view")];
    for (let node = target; node; node = node.parentElement) {
      if (scrollers.includes(node) && node.scrollHeight > node.clientHeight) return node.scrollTop <= 0;
    }
    return (document.scrollingElement?.scrollTop ?? 0) <= 0;
  },
  refresh: async () => {
    rememberPosition();
    if (!state.repositories.length) await discover();
    await refresh();
    const error = [state.listMessage !== "No runs yet." ? state.listMessage : "", state.statusError, state.historyError, state.eventError, state.discoveryMessage].filter(Boolean).join(" · ");
    if (error) throw new Error(error);
  },
  feedback: (message, busy = false) => {
    get("refresh-feedback").hidden = !message;
    get("refresh-feedback").className = "refresh-feedback" + (busy ? " refreshing" : message.startsWith("Refresh failed") ? " failed" : "");
    get("refresh-message").textContent = message;
  },
});
void discover();
