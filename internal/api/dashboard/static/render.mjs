import { sortedExecutions, displayEventKey } from "./state.mjs";
import { inspectedValue, visibleOutput } from "./output.mjs";
export { eventPresentation, decodeInline } from "./output.mjs";

const outputViews = new WeakMap();
const TERMINAL_RUN_STATES = new Set([
  "completed", "failed", "canceled", "timed_out", "terminated", "continued",
]);

export function outputFollowLabel(state) {
  if (state.omitted) return `${state.omitted} earlier events omitted · retained window only`;
  const jobState = state.status?.state ?? state.executions.get(state.executionId)?.state;
  const tabState = state.agentTabs?.find(tab => tab.id === state.selectedAgentTab)?.state;
  const status = TERMINAL_RUN_STATES.has(jobState) ? jobState : tabState ?? jobState;
  if (TERMINAL_RUN_STATES.has(status)) return state.follow ? "End of recorded output" : "Browsing recorded output";
  if (status === "running") return state.follow ? "Following latest output" : "Auto-scroll paused";
  return "Waiting for output";
}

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
  const matches = progress?.step === visit.step_id && progress?.visit === visit.visit;
  const state = visit.state ?? (matches ? progress.stage : "waiting");
  const current = state === "running" || state === "queued";
  return {current, icon: current ? "◉" : state === "completed" ? "✓" :
    ["failed", "canceled", "timed_out", "terminated"].includes(state) ? "×" : "○"};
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
  get("new-execution").disabled=!repository || !repository.workflows.length;
  get("empty-new-execution").disabled=get("new-execution").disabled;
  get("crumb").textContent=repository?.id??"";
  get("intro").hidden=!state.executionId;
  get("output-panel").hidden=!state.executionId;
  get("details-bottom").hidden=!state.executionId;
  get("empty-state").hidden=!!state.executionId;
  get("empty-title").textContent=state.listLoading?"Loading executions…":!repository?"Select a repository":state.listMessage && state.listMessage!=="No executions yet."?"Execution detail unavailable":"Ready for your first execution.";
  get("empty-message").textContent=state.listLoading?"Finding the latest execution for this repository.":!repository?state.discoveryMessage:state.listMessage && state.listMessage!=="No executions yet."?state.listMessage:"Choose a workflow and start a task. Its progress and output will appear here.";
  get("empty-new-execution").hidden=!repository || state.listLoading;
  get("more-repositories").hidden = !state.repositoryCursor;
  get("discovery-message").textContent = state.discoveryMessage;
  get("more-executions").hidden = !state.hasMoreExecutions;
  get("list-message").textContent = state.listMessage;
  get("execution-count").textContent = String(state.executions.size).padStart(2, "0");
  const executions = sortedExecutions(state),
    jobKey = JSON.stringify([state.executionId, executions]);
  if (get("executions").dataset.version !== jobKey) {
    const fragment = doc.createDocumentFragment();
    for (const job of executions) {
      const button = node("button", "execution");
      button.type = "button";
      button.setAttribute("aria-pressed", String(job.execution_id === state.executionId));
      const top = node("span", "execution-top");
      top.append(node("span", "execution-id", job.execution_id));
      const dot = node("span", "dot " + (job.state ?? "unknown"));
      dot.setAttribute("aria-label", job.state ?? "unknown");
      top.append(dot);
      button.append(
        node("span", "execution-title", job.accepted_snapshot?.inputs?.task_title ?? job.accepted_snapshot?.inputs?.task ?? job.workflow ?? "Workflow unknown"),
        top,
        node("span", "execution-time", `${job.state} · ${time(job.started_at)}`),
      );
      button.onclick = () => actions.selectExecution(state.repository, job.execution_id);
      fragment.append(button);
    }
    get("executions").replaceChildren(fragment);
    get("executions").dataset.version = jobKey;
  }
  const detail = state.detail,
    current = state.status,
    recorded = current ?? state.executions.get(state.executionId);
  const progress = current?.execution_progress;
  get("workflow").textContent =
    recorded?.workflow ??
    progress?.workflow ??
    (state.executionId ? "Workflow execution" : "Select a execution");
  const taskInputs =
    recorded?.accepted_snapshot?.inputs ??
    state.executions.get(state.executionId)?.accepted_snapshot?.inputs ??
    {};
  get("title").textContent = state.executionId
    ? taskInputs.task_title || taskInputs.task || "Workflow execution"
    : "Your workflow activity, live.";
  const status = current?.state;
  get("status").hidden = !state.executionId;
  get("status").textContent = status || "Loading…";
  get("status").className = "badge " + (status || "loading");
  get("status").setAttribute("aria-hidden", String(!status));
  get("metadata").replaceChildren();
  if (state.executionId) {
    get("metadata").append(
      node("code", "", state.executionId),
      node("span", "", state.repository),
      node("span", "", time(recorded?.started_at)),
    );
  }
  get("status-message").textContent = [state.statusError, state.detailError]
    .filter(Boolean)
    .join(" · ");
  get("workflow-panel").hidden = !state.executionId;
  get("observed").textContent = detail
    ? "Recorded detail loaded · " + time(state.detailObservedAt)
    : "Waiting for recorded state";
  const pipeline = get("pipeline");
  pipeline.replaceChildren();
  pipeline.setAttribute("aria-busy", String(!detail && !progress));
  const visits = detail?.visits ?? [];
  const temporalExecutions = detail?.temporal_executions ?? [];
  const activeExecution = temporalExecutions.at(-1)?.temporal_execution_id;
  const executionGroups = new Map(temporalExecutions.map((e, i) => [e.temporal_execution_id, { ...e, number: i + 1 }]));
  const groupIDs = new Set(visits.map(v => v.temporal_execution_id).filter(Boolean));
  if (progress && activeExecution) groupIDs.add(activeExecution);
  const showGroups = groupIDs.size > 1;
  let lastExecution = null;
  const appendVisit = (visit, view) => {
    if (showGroups && visit.temporal_execution_id !== lastExecution) {
      const execution = executionGroups.get(visit.temporal_execution_id);
      const label = node("span", "visit-execution", execution
        ? `Temporal execution ${execution.number} · ${execution.state}`
        : "Execution");
      label.title = visit.temporal_execution_id ?? "";
      pipeline.append(label);
      lastExecution = visit.temporal_execution_id;
    }
    const step = node("div", "step" + (view.current ? " current" : ""));
    step.append(
      node("span", "step-icon", view.icon),
      node("span", "", `${visit.step_id} · visit ${visit.visit}`),
    );
    pipeline.append(step);
  };
  for (const visit of visits) {
    const currentProgress = !visit.temporal_execution_id || !activeExecution || visit.temporal_execution_id === activeExecution
      ? progress : null;
    appendVisit(visit, visitPresentation(currentProgress, visit));
  }
  if (progress && !visits.some(v =>
    v.step_id === progress.step && v.visit === progress.visit &&
    (!activeExecution || v.temporal_execution_id === activeExecution))) {
    const visit = { temporal_execution_id: activeExecution, step_id: progress.step || progress.stage, visit: progress.visit };
    appendVisit(visit, visitPresentation(progress, visit));
  }
  if (!pipeline.childNodes.length) {
    const placeholder = node("div", "step");
    placeholder.append(
      node("span", "step-icon", "○"),
      node("span", "", detail ? "No step visits recorded yet." : "Loading step visits…"),
    );
    pipeline.append(placeholder);
  }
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
  for (const execution of detail?.temporal_executions ?? []) {
    const executionDetails = node("details", "");
    executionDetails.dataset.execution = execution.temporal_execution_id;
    executionDetails.open = openExecutions.has(execution.temporal_execution_id);
    executionDetails.append(
      node(
        "summary",
        "",
        `Temporal execution ${execution.temporal_execution_id} · ${execution.state} · ${execution.collection_status}`,
      ),
    );
    if (execution.temporal?.run_id) executionDetails.append(node("p", "", "Temporal Run ID: " + execution.temporal.run_id));
    for (const attempt of (detail.attempts ?? []).filter(
      (a) => a.temporal_execution_id === execution.temporal_execution_id,
    ))
      executionDetails.append(
        node(
          "p",
          "",
          `${attempt.operation || attempt.step_id || "Operation"}${attempt.phase ? " / " + attempt.phase : ""} · attempt ${attempt.attempt} · ${attempt.state}${attempt.worker_observed ? " · worker observed" : ""}`,
        ),
      );
    for (const session of (detail.sessions ?? []).filter(
      (s) => s.temporal_execution_id === execution.temporal_execution_id,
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
      executionDetails.append(node("p", "", labels.join(" · ")));
    }
    for (const pending of execution.pending_operations ?? [])
      executionDetails.append(
        node(
          "p",
          "",
          `${pending.operation}${pending.phase ? " / " + pending.phase : ""} · attempt ${pending.attempt} · ${pending.state} · snapshot ${time(pending.observed_at)}`,
        ),
      );
    activity.append(executionDetails);
  }
  const warnings = [];
  for (const e of detail?.temporal_executions ?? [])
    if (e.collection_status === "unavailable" || e.collection_error)
      warnings.push(
        `Temporal execution ${e.temporal_execution_id}: ${e.collection_status}${e.collection_error ? " · " + e.collection_error : ""}`,
      );
  const processing = detail?.processing;
  if (processing?.pending)
    warnings.push(`${processing.pending} records awaiting processing`);
  if (processing?.failed)
    warnings.push(`${processing.failed} records failed processing`);
  if (processing?.unsupported)
    warnings.push(
      `${processing.unsupported} records have unsupported interpretation`,
    );
  for (const session of detail?.sessions ?? []) {
    if (session.capture_complete === false)
      warnings.push(
        `Session ${session.id}: capture incomplete${session.diagnostic ? " · " + session.diagnostic : ""}`,
      );
  }
  get("detail-warnings").textContent = warnings.join(" · ");
  get("collection").textContent = state.executionId
    ? "Recorded workflow activity"
    : "Recorded workflow output";
  get("connection").textContent = state.connection;
  get("jump-top").disabled = !state.executionId;
  get("jump").hidden = state.follow || !state.executionId;
  get("jump").textContent = `${state.newMessages ? state.newMessages + " new messages · " : ""}↓ Jump to latest`;
  get("follow-state").textContent = outputFollowLabel(state);
  const tabs = state.agentTabs ?? [];
  const selectedTab = tabs.find(tab => tab.id === state.selectedAgentTab);
  const tabList = get("agent-tabs"), tabSelect = get("agent-select");
  tabList.hidden = tabSelect.hidden = tabs.length === 0;
  get("output-title-label").hidden = tabs.length > 0;
  const tabSignature = JSON.stringify(tabs.map(tab => [tab.id, tab.label]));
  if (tabList.dataset.signature !== tabSignature) {
    tabList.replaceChildren(); tabSelect.replaceChildren();
    tabs.forEach((tab, index) => {
      const button = node("button", "agent-tab", tab.label);
      button.type = "button"; button.dataset.tab = tab.id;
      button.setAttribute("role", "tab"); button.setAttribute("aria-controls", "output-scroll");
      button.onclick = () => actions.selectAgentTab?.(tab.id);
      button.onkeydown = event => {
        if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
        event.preventDefault();
        const next = (index + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) % tabs.length;
        actions.selectAgentTab?.(tabs[next].id);
        tabList.children[next].focus?.();
      };
      tabList.append(button);
      const option = node("option", "", tab.label); option.value = tab.id; tabSelect.append(option);
    });
    tabList.dataset.signature = tabSignature;
  }
  tabs.forEach((tab, index) => {
    const button = tabList.children[index];
    button.setAttribute("aria-selected", String(tab.id === state.selectedAgentTab));
    button.tabIndex = tab.id === state.selectedAgentTab ? 0 : -1;
    button.dataset.state = tab.state;
    button.title = `${tab.workerID} · ${tab.stepID} · visit ${tab.visit} · temporal execution ${tab.temporalExecutionID} · ${tab.state}`;
  });
  tabSelect.value = state.selectedAgentTab ?? "";
  tabSelect.onchange = event => actions.selectAgentTab?.(event.target.value);
  get("output-scroll").setAttribute("role", "tabpanel");
  get("output-scroll").setAttribute("aria-label", selectedTab ? `Agent output · ${selectedTab.label}` : "Scrollable agent output");
  if (TERMINAL_RUN_STATES.has(selectedTab?.state) || TERMINAL_RUN_STATES.has(status))
    get("connection").textContent = "Recorded output";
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
    (state.outputLoading ? "Loading saved output…" : !state.executionId
      ? "Choose a repository and execution to view saved and live agent output."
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
