import { sortedJobs, displayEventKey } from "./state.mjs";
import { inspectedValue, visibleOutput } from "./output.mjs";
import { repositoryPath } from "./routes.mjs";
export { eventPresentation, decodeInline } from "./output.mjs";

const outputViews = new WeakMap();

const INSPECTION_ENTRY_LIMIT = 200;
const INSPECTION_NODE_LIMIT = 1000;
const INSPECTION_DEPTH_LIMIT = 12;
export function renderStructured(doc, value) {
  let count = 0;
  function build(value, depth = 0) {
    const node = doc.createElement("div");
    node.className = "inspect-value";
    if (value === null || typeof value !== "object") {
      node.classList.add(
        typeof value === "string" ? "inspect-text" : "inspect-literal",
      );
      node.textContent = value === null ? "null" : String(value);
      return node;
    }
    if (depth >= INSPECTION_DEPTH_LIMIT || count++ >= INSPECTION_NODE_LIMIT) {
      node.textContent = "Additional content available in original download.";
      return node;
    }
    const entries = Object.entries(value),
      details = doc.createElement("details"),
      summary = doc.createElement("summary");
    details.className = "inspect-node";
    details.open = depth < 2;
    summary.textContent = `${Array.isArray(value) ? "List" : "Object"} · ${entries.length} ${Array.isArray(value) ? "items" : "fields"}`;
    details.append(summary);
    for (const [key, item] of entries.slice(0, INSPECTION_ENTRY_LIMIT)) {
      if (count++ >= INSPECTION_NODE_LIMIT) break;
      const row = doc.createElement("div");
      row.className = "inspect-row";
      const label = doc.createElement("span");
      label.className = "inspect-key";
      label.textContent = key;
      row.append(label, build(item, depth + 1));
      details.append(row);
    }
    if (
      entries.length > INSPECTION_ENTRY_LIMIT ||
      count >= INSPECTION_NODE_LIMIT
    ) {
      const note = doc.createElement("p");
      note.className = "caption";
      note.textContent =
        "Preview truncated. Download original for complete content.";
      details.append(note);
    }
    return details;
  }
  return build(value);
}
export function visitPresentation(progress, visit) {
  const matches =
    progress?.step === visit.step_id && progress?.visit === visit.visit;
  const current =
    matches && (progress.stage === "running" || progress.stage === "queued");
  return {
    current,
    icon: current
      ? "◉"
      : matches && progress.stage === "failed"
        ? "×"
        : visit.result || (matches && progress.stage === "completed")
          ? "✓"
          : "○",
  };
}
export function render(root, state, actions) {
  const doc = root.ownerDocument ?? root;
  const get = (id) => root.querySelector("#" + id);
  const node = (tag, className, text) => {
    const el = doc.createElement(tag);
    if (className) el.className = className;
    if (text != null) el.textContent = text;
    return el;
  };
  const time = (value) => {
    const date = new Date(value);
    return value && !Number.isNaN(date.valueOf())
      ? date.toLocaleString()
      : "Time unknown";
  };
  const repo = get("repository");
  const options=state.repositories;
  const optionKey=JSON.stringify(options);
  if(repo.dataset.options!==optionKey) {
    repo.replaceChildren();
    if(!options.length)repo.append(node("option","",state.catalogLoaded?"No configured repositories":"Loading repositories…"));
    for(const entry of options) {
      const option=node("option","",entry.id);option.value=entry.id;repo.append(option);
    }
    repo.dataset.options=optionKey;
  }
  repo.value=state.repository;
  const repository=options.find(r=>r.id===state.repository);
  get("new-run").disabled=!repository || !repository.workflows.length;
  get("empty-new-run").disabled=get("new-run").disabled;
  get("runs-link").href=repository?repositoryPath(repository.id):"/";
  get("crumb").textContent=repository?.id??"";
  get("intro").hidden=!state.jobId;
  get("output-panel").hidden=!state.jobId;
  get("details-bottom").hidden=!state.jobId;
  get("empty-state").hidden=!!state.jobId;
  get("empty-title").textContent=state.listLoading?"Loading runs…":!repository?"Select a repository":state.listMessage && state.listMessage!=="No runs yet."?"Run history unavailable":"Ready for your first run.";
  get("empty-message").textContent=state.listLoading?"Finding the latest run for this repository.":!repository?state.discoveryMessage:state.listMessage && state.listMessage!=="No runs yet."?state.listMessage:"Choose a workflow and start a task. Its progress and output will appear here.";
  get("empty-new-run").hidden=!repository || state.listLoading;
  get("more-repositories").hidden = !state.repositoryCursor;
  get("discovery-message").textContent = state.discoveryMessage;
  get("more-jobs").hidden = !state.hasMoreJobs;
  get("list-message").textContent = state.listMessage;
  get("run-count").textContent = String(state.jobs.size).padStart(2, "0");
  const jobs = sortedJobs(state),
    jobKey = JSON.stringify([state.jobId, jobs]);
  if (get("runs").dataset.version !== jobKey) {
    const fragment = doc.createDocumentFragment();
    for (const job of jobs) {
      const button = node("button", "run");
      button.type = "button";
      button.setAttribute("aria-pressed", String(job.id === state.jobId));
      const top = node("span", "run-top");
      top.append(node("span", "run-id", job.id));
      const dot = node("span", "dot " + (job.state ?? "unknown"));
      dot.setAttribute("aria-label", job.state ?? "unknown");
      top.append(dot);
      button.append(
        top,
        node("span", "run-title", job.accepted_snapshot?.inputs?.task_title ?? job.accepted_snapshot?.inputs?.task ?? job.workflow ?? "Workflow unknown"),
        node("span", "run-time", `${job.state} · ${time(job.started_at)}`),
      );
      button.onclick = () => actions.selectJob(state.repository, job.id);
      fragment.append(button);
    }
    get("runs").replaceChildren(fragment);
    get("runs").dataset.version = jobKey;
  }
  const history = state.history,
    current = state.status,
    recorded = history?.job ?? state.jobs.get(state.jobId);
  const progress = current?.execution_progress;
  get("workflow").textContent =
    recorded?.workflow ??
    progress?.workflow ??
    (state.jobId ? "Workflow run" : "Select a run");
  const taskInputs =
    recorded?.accepted_snapshot?.inputs ??
    state.jobs.get(state.jobId)?.accepted_snapshot?.inputs ??
    {};
  get("title").textContent = state.jobId
    ? taskInputs.task_title || taskInputs.task || "Workflow run"
    : "Your workflow activity, live.";
  const status = current?.state ?? recorded?.state;
  get("status").hidden = !state.jobId;
  get("status").textContent = status || "Loading…";
  get("status").className = "badge " + (status || "loading");
  get("status").setAttribute("aria-hidden", String(!status));
  get("metadata").replaceChildren();
  if (state.jobId) {
    get("metadata").append(
      node("code", "", state.jobId),
      node("span", "", state.repository),
      node("span", "", time(recorded?.started_at)),
    );
  }
  get("status-message").textContent = [state.statusError, state.historyError]
    .filter(Boolean)
    .join(" · ");
  get("workflow-panel").hidden = !state.jobId;
  get("observed").textContent = history
    ? "Observed execution · " + time(state.historyObservedAt)
    : "Waiting for recorded state";
  const pipeline = get("pipeline");
  pipeline.replaceChildren();
  for (const visit of history?.visits ?? []) {
    const view = visitPresentation(progress, visit);
    const step = node("div", "step" + (view.current ? " current" : ""));
    step.append(
      node("span", "step-icon", view.icon),
      node("span", "", `${visit.step_id} · visit ${visit.visit}`),
    );
    pipeline.append(step);
  }
  if (
    progress &&
    !history?.visits?.some(
      (v) => v.step_id === progress.step && v.visit === progress.visit,
    )
  ) {
    const view = visitPresentation(progress, {
      step_id: progress.step,
      visit: progress.visit,
    });
    const step = node("div", "step" + (view.current ? " current" : ""));
    step.append(
      node("span", "step-icon", view.icon),
      node(
        "span",
        "",
        `${progress.step || progress.stage} · visit ${progress.visit}`,
      ),
    );
    pipeline.append(step);
  }
  if (!pipeline.childNodes.length)
    pipeline.append(node("span", "caption", "No step visits recorded yet."));
  const activity = get("activity"),
    openExecutions = new Set(
      [...activity.querySelectorAll("details[open]")].map(
        (d) => d.dataset.execution,
      ),
    );
  activity.replaceChildren();
  if (progress)
    activity.append(
      node(
        "div",
        "",
        `${progress.stage} / ${progress.worker || "Worker unknown"} / visit ${progress.visit}`,
      ),
    );
  for (const execution of history?.executions ?? []) {
    const detail = node("details", "");
    detail.dataset.execution = execution.id;
    detail.open = openExecutions.has(execution.id);
    detail.append(
      node(
        "summary",
        "",
        `Execution ${execution.id} · ${execution.state} · ${execution.collection_status}`,
      ),
    );
    for (const attempt of (history.attempts ?? []).filter(
      (a) => a.execution_id === execution.id,
    ))
      detail.append(
        node(
          "p",
          "",
          `${attempt.activity_type ?? attempt.activity_id} · attempt ${attempt.attempt} · ${attempt.state}${attempt.worker_observed ? " · worker observed" : ""}`,
        ),
      );
    for (const session of (history.sessions ?? []).filter(
      (s) => s.execution_id === execution.id,
    )) {
      const model = session.model ?? {};
      const labels = [session.worker_id || "Agent"];
      if (session.step_id) labels.push(session.step_id);
      if (session.visit != null) labels.push(`visit ${session.visit}`);
      if (model.backend) labels.push(model.backend);
      labels.push(`Requested model: ${model.requested_model || "unknown"}`);
      if (model.reasoning_effort)
        labels.push(`Reasoning effort: ${model.reasoning_effort}`);
      if (model.reported_model)
        labels.push(`Reported model: ${model.reported_model}`);
      detail.append(node("p", "", labels.join(" · ")));
    }
    for (const pending of execution.pending_activities ?? [])
      detail.append(
        node(
          "p",
          "",
          `${pending.activity_type} · attempt ${pending.attempt} · ${pending.state} · snapshot ${time(pending.observed_at)}`,
        ),
      );
    activity.append(detail);
  }
  const warnings = [];
  for (const e of history?.executions ?? [])
    if (e.collection_status !== "complete")
      warnings.push(
        `Execution ${e.id}: ${e.collection_status}${e.collection_error ? " · " + e.collection_error : ""}`,
      );
  const processing = history?.processing;
  if (processing?.pending)
    warnings.push(`${processing.pending} records awaiting processing`);
  if (processing?.failed)
    warnings.push(`${processing.failed} records failed processing`);
  if (processing?.unsupported)
    warnings.push(
      `${processing.unsupported} records have unsupported interpretation`,
    );
  for (const session of history?.sessions ?? []) {
    if (session.capture_complete === false)
      warnings.push(
        `Session ${session.id}: capture incomplete${session.diagnostic ? " · " + session.diagnostic : ""}`,
      );
    if (session.model?.backend === "claude")
      warnings.push("Claude live event capture is not yet supported.");
  }
  get("history-warnings").textContent = warnings.join(" · ");
  get("collection").textContent = state.jobId
    ? "Recorded history and observed Temporal state"
    : "Recorded output and Temporal state";
  get("connection").textContent = state.connection;
  get("jump-top").disabled = !state.jobId;
  get("jump").hidden = state.follow || !state.jobId;
  get("jump").textContent = `${state.newMessages ? state.newMessages + " new messages · " : ""}↓ Jump to latest`;
  get("follow-state").textContent = state.omitted
    ? `${state.omitted} earlier events omitted · retained window only`
    : state.follow
      ? "Following latest output"
      : "Auto-scroll paused";
  const entries = get("entries");
  let cached = outputViews.get(entries);
  if (!cached || cached.revision !== state.revision) {
    entries.replaceChildren();
    cached = { revision: state.revision, version: -1, output: [], nodes: new Map() };
    outputViews.set(entries, cached);
  }
  const changed = cached.version !== state.eventsVersion;
  if (changed) cached.output = visibleOutput(state);
  const output = cached.output;
  get("output-message").textContent =
    state.eventError ||
    (!state.jobId
      ? "Choose a repository and run to view saved and live agent output."
      : output.length
        ? ""
        : "No agent output yet. Captured prompts and agent messages appear here when published.");
  if (changed) {
    const desired = [],
      nextNodes = new Map();
    let lastGroup = "";
    const openEvents = new Set(
      [...entries.querySelectorAll("details[open]")].map(
        (d) => d.dataset.event,
      ),
    );
    for (const { event, view } of output) {
      const outputId = displayEventKey(event);
      const group = [
        event.step_id && `${event.step_id} · visit ${event.visit ?? "?"}`,
        event.worker_id,
      ]
        .filter(Boolean)
        .join(" / ");
      if (group && group !== lastGroup) {
        const key = "group:" + outputId;
        const previous = cached.nodes.get(key);
        const label = previous?.text === group ? previous.node : node("div", "group-label", group);
        desired.push(label);
        nextNodes.set(key, { node: label, text: group });
        lastGroup = group;
      }
      const key = "event:" + outputId;
      const previous = cached.nodes.get(key);
      if (previous?.event === event) {
        desired.push(previous.node);
        nextNodes.set(key, previous);
        continue;
      }
      const article = node("article", "entry"),
        stamp = node(
          "time",
          "timestamp",
          event.occurred_at || event.received_at
            ? new Date(
                event.occurred_at ?? event.received_at,
              ).toLocaleTimeString()
            : "—",
        );
      article.dataset.outputId = outputId;
      const body = node("div", "");
      body.append(
        node("div", "entry-label " + view.kind, view.label),
        node(
          view.kind === "message" || view.kind === "prompt" ? "p" : "pre",
          view.kind === "prompt"
            ? "prompt-message"
            : view.kind === "message"
              ? "message"
              : "command-block",
          view.text,
        ),
      );
      const details = node("details", "");
      details.dataset.event = outputId;
      details.open = openEvents.has(outputId);
      details.append(node("summary", "", "Event details"));
      let built = false;
      const buildDetails = () => {
        if (!details.open || built) return;
        built = true;
        details.append(renderStructured(doc, inspectedValue(event)));
      };
      details.addEventListener("toggle", buildDetails);
      buildDetails();
      if (event.source_record_id) {
        const inspect = node("button", "quiet", "Inspect original");
        inspect.type = "button";
        inspect.onclick = () => actions.inspectSource(event);
        details.append(inspect);
      }
      body.append(details);
      article.append(stamp, body);
      desired.push(article);
      nextNodes.set(key, { node: article, event });
    }
    const retained = new Set(desired);
    for (const child of [...entries.childNodes]) {
      if (!retained.has(child)) child.remove();
    }
    let position = entries.firstChild;
    for (const child of desired) {
      if (child !== position) entries.insertBefore(child, position);
      position = child.nextSibling;
    }
    cached.nodes = nextNodes;
    cached.version = state.eventsVersion;
  }
  return changed && output.length > 0;
}
