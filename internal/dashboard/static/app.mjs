import {
  createState,
  selectJob,
  applyEvent,
  mergeJobs,
  isCurrent,
  isAtBottom,
  jumpToTop,
  REFRESH_INTERVAL_MS,
  PAGE_SIZE,
} from "./state.mjs";
import { render, renderStructured } from "./render.mjs";
import { inlineBytes, sourcePresentation } from "./output.mjs";

const state = createState(),
  root = document;
const get = (id) => root.getElementById(id);
const RECONNECT_DELAY_MS = 3000;
const API_BASE_PATH = "/api";
const JOBS_PATH = API_BASE_PATH + "/jobs";
const REPOSITORIES_PATH = API_BASE_PATH + "/repositories";
let selectionController = new AbortController(),
  discoveryController = new AbortController();
let stream = null,
  reconnectTimer = null,
  refreshing = false,
  discovering = false;
let pageStarts = ["0"],
  tailCursor = "0",
  repositoryComplete = false;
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
const paint = () => render(root, state, actions);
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
  const controller = discoveryController;
  try {
    const cursor = state.repositoryCursor;
    const params = new URLSearchParams({ limit: String(PAGE_SIZE) });
    if (cursor) params.set("cursor", cursor);
    const page = await request(
      REPOSITORIES_PATH + "?" + params,
      controller.signal,
    );
    if (controller !== discoveryController) return;
    state.repositories = [...new Set([...state.repositories, ...page.items])];
    state.repositoryCursor = page.next_cursor;
    repositoryComplete = !page.next_cursor;
    state.discoveryMessage = state.repositories.length
      ? ""
      : "No repositories have recorded jobs yet.";
    if (!state.repository && state.repositories.length && !state.jobId) {
      navigate(state.repositories[0], "");
      return;
    }
  } catch (error) {
    if (error.name !== "AbortError")
      state.discoveryMessage = "Repository history " + error.message;
  } finally {
    discovering = false;
    paint();
  }
}

async function jobPage(start, revision, signal) {
  const params = new URLSearchParams({
    limit: String(PAGE_SIZE),
    cursor: start,
  });
  if (state.repository) params.set("repository", state.repository);
  const page = await request(JOBS_PATH + "?" + params, signal);
  if (!isCurrent(state, revision)) return null;
  mergeJobs(state, page.items);
  return page;
}
async function loadMore() {
  if (refreshing || !state.repository) return;
  refreshing = true;
  const revision = state.revision,
    signal = selectionController.signal,
    start = tailCursor;
  try {
    const page = await jobPage(start, revision, signal);
    if (!page) return;
    if (!pageStarts.includes(start)) pageStarts.push(start);
    tailCursor = page.next_cursor;
    state.hasMoreJobs = page.items.length === PAGE_SIZE;
    state.listMessage = state.hasMoreJobs
      ? "Partial list · load more to see all recorded runs."
      : state.jobs.size
        ? "All recorded runs loaded."
        : "No recorded runs for this repository.";
  } catch (error) {
    if (isCurrent(state, revision) && error.name !== "AbortError")
      state.listMessage = error.message;
  } finally {
    if (isCurrent(state, revision)) refreshing = false;
    paint();
  }
}

async function refresh() {
  if (refreshing) return;
  refreshing = true;
  const revision = state.revision,
    signal = selectionController.signal,
    path = state.jobId ? jobPath() : null;
  const work = [];
  if (state.repository)
    work.push(
      (async () => {
        try {
          for (const start of [...pageStarts]) {
            const page = await jobPage(start, revision, signal);
            if (!page) return;
            if (start === pageStarts.at(-1)) {
              tailCursor = page.next_cursor;
              state.hasMoreJobs = page.items.length === PAGE_SIZE;
            }
          }
          // An exhausted final page can acquire new jobs; re-read it on every refresh.
          state.listMessage = state.hasMoreJobs
            ? "Partial list · load more to see all recorded runs."
            : state.jobs.size
              ? "All recorded runs loaded."
              : "No recorded runs for this repository.";
        } catch (error) {
          if (isCurrent(state, revision) && error.name !== "AbortError")
            state.listMessage = error.message;
        }
      })(),
    );
  if (path) {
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
    refreshing = false;
    paint();
  }
}

function connect(revision) {
  if (!isCurrent(state, revision) || !state.jobId) return;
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

function navigate(repository, jobId, updateURL = true) {
  const changedRepository = repository !== state.repository;
  selectionController.abort();
  selectionController = new AbortController();
  stream?.close();
  stream = null;
  clearTimeout(reconnectTimer);
  sourceRequest?.abort();
  sourceRevision++;
  get("source-dialog").close();
  const revision = selectJob(state, repository, jobId);
  refreshing = false;
  if (changedRepository) {
    pageStarts = ["0"];
    tailCursor = "0";
    state.hasMoreJobs = false;
    state.listMessage = "Loading recorded runs…";
  }
  if (updateURL) {
    const url = new URL(location.href);
    if (repository) url.searchParams.set("repository", repository);
    else url.searchParams.delete("repository");
    if (jobId) url.searchParams.set("job", jobId);
    else url.searchParams.delete("job");
    history.pushState(null, "", url);
  }
  paint();
  if (jobId) connect(revision);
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

get("repository").onchange = (event) => navigate(event.target.value, "");
get("more-repositories").onclick = () => void discover();
get("more-jobs").onclick = () => void loadMore();
get("jump-top").onclick = () => {
  jumpToTop(state, get("output-scroll"));
  paint();
};
get("jump").onclick = () => {
  state.follow = true;
  get("output-scroll").scrollTop = get("output-scroll").scrollHeight;
  paint();
};
get("output-scroll").addEventListener(
  "scroll",
  () => {
    state.follow = isAtBottom(get("output-scroll"));
    get("jump").hidden = state.follow;
    get("follow-state").textContent = state.omitted
      ? `${state.omitted} earlier events omitted · retained window only`
      : state.follow
        ? "Following latest output"
        : "Auto-scroll paused";
  },
  { passive: true },
);
new ResizeObserver(() => {
  if (state.follow)
    get("output-scroll").scrollTop = get("output-scroll").scrollHeight;
}).observe(get("output-scroll"));
get("close-source").onclick = () => get("source-dialog").close();
get("source-dialog").addEventListener("close", () => {
  sourceRequest?.abort();
  sourceRevision++;
  clearSourceDownload();
});
window.addEventListener("popstate", () => {
  const params = new URL(location.href).searchParams;
  navigate(params.get("repository") ?? "", params.get("job") ?? "", false);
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
    if (repositoryComplete && !state.repositoryCursor) {
      repositoryComplete = false;
      void discover();
    }
  }
}, REFRESH_INTERVAL_MS);
window.addEventListener("pagehide", () => {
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
    void refresh();
    if (state.jobId) connect(state.revision);
  }
});
const params = new URL(location.href).searchParams;
navigate(params.get("repository") ?? "", params.get("job") ?? "", false);
void discover();
