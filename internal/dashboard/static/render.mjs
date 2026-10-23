import { displayEvents, sortedJobs } from "./state.mjs";

const json = (value) => JSON.stringify(value, null, 2) ?? "";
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
export function decodeInline(value) {
  const binary = atob(value);
  return new TextDecoder().decode(
    Uint8Array.from(binary, (c) => c.charCodeAt(0)),
  );
}
export function eventPresentation(event) {
  const payload = event.payload ?? {},
    item = payload.item ?? {};
  const phase = event.type?.split(".").at(-1) ?? "";
  if (
    event.type?.startsWith("message.") ||
    event.type?.startsWith("reasoning.")
  )
    return {
      label: event.type.startsWith("reasoning.") ? "Reasoning" : "Agent",
      text: item.text ?? json(payload),
      kind: "message",
    };
  if (event.type?.startsWith("command."))
    return {
      label: `Command · ${phase}`,
      text:
        "$ " +
        (item.command ?? "") +
        "\n" +
        (item.aggregated_output ?? "") +
        (item.exit_code != null ? "\nExit code: " + item.exit_code : ""),
      kind: "command",
    };
  if (event.type?.startsWith("files."))
    return {
      label: `Files · ${phase}`,
      text:
        (item.changes ?? [])
          .map((c) => `${c.kind ?? "changed"}  ${c.path ?? ""}`)
          .join("\n") || json(payload),
      kind: "files",
    };
  if (event.type === "output.chunk") {
    try {
      return {
        label: `Terminal · ${payload.stream ?? "output"}`,
        text: decodeInline(payload.data),
        kind: "command",
      };
    } catch {
      return {
        label: "Terminal · undecodable output",
        text: json(payload),
        kind: "error",
      };
    }
  }
  const error = /failed|error|degraded/.test(event.type ?? "");
  return {
    label: event.type ?? "Unknown event",
    text: json(payload),
    kind: error ? "error" : "command",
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
  const options =
    state.repositories.includes(state.repository) || !state.repository
      ? state.repositories
      : [state.repository, ...state.repositories];
  const optionKey = JSON.stringify(options);
  if (repo.dataset.options !== optionKey) {
    repo.replaceChildren();
    if (!options.length)
      repo.append(
        node(
          "option",
          "",
          state.discoveryMessage || "No recorded repositories",
        ),
      );
    for (const name of options) {
      const option = node(
        "option",
        "",
        name.replace(/^https:\/\/github.com\//, "").replace(/\.git$/, ""),
      );
      option.value = name;
      repo.append(option);
    }
    repo.dataset.options = optionKey;
  }
  repo.value = state.repository;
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
        node("span", "run-title", job.workflow ?? "Workflow unknown"),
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
  get("title").textContent = state.jobId || "Your workflow activity, live.";
  const status = current?.state ?? recorded?.state;
  get("status").hidden = !status;
  get("status").textContent = status ?? "";
  get("status").className = "badge " + (status ?? "unknown");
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
  get("replay").disabled = !state.jobId;
  get("jump").hidden = state.follow || !state.jobId;
  get("follow-state").textContent = state.omitted
    ? `${state.omitted} earlier events omitted · retained window only`
    : state.follow
      ? "Following latest output"
      : "Auto-scroll paused";
  get("output-message").textContent =
    state.eventError ||
    (!state.jobId
      ? "Choose a repository and run to view saved and live agent output."
      : state.events.size
        ? ""
        : "Waiting for recorded events. Provider output appears when published.");
  const entries = get("entries"),
    version = state.revision + ":" + state.eventsVersion;
  if (entries.dataset.version !== version) {
    const scroll = get("output-scroll"),
      top = scroll.scrollTop,
      fragment = doc.createDocumentFragment();
    let lastGroup = "";
    const openEvents = new Set(
      [...entries.querySelectorAll("details[open]")].map(
        (d) => d.dataset.event,
      ),
    );
    for (const event of displayEvents(state)) {
      const group = [
        event.step_id && `${event.step_id} · visit ${event.visit ?? "?"}`,
        event.session_id && `session ${event.session_id}`,
        event.execution_id && `execution ${event.execution_id}`,
      ]
        .filter(Boolean)
        .join(" / ");
      if (group && group !== lastGroup) {
        fragment.append(node("div", "group-label", group));
        lastGroup = group;
      }
      const view = eventPresentation(event),
        article = node("article", "entry"),
        stamp = node(
          "time",
          "timestamp",
          event.occurred_at || event.received_at
            ? new Date(
                event.occurred_at ?? event.received_at,
              ).toLocaleTimeString()
            : "—",
        );
      const body = node("div", "");
      body.append(
        node("div", "entry-label " + view.kind, view.label),
        node(
          view.kind === "message" ? "p" : "pre",
          view.kind === "message" ? "message" : "command-block",
          view.text,
        ),
      );
      const details = node("details", "");
      details.dataset.event = event.id;
      details.open = openEvents.has(event.id);
      details.append(
        node("summary", "", "Event details"),
        node("pre", "", json(event)),
      );
      if (event.source_record_id) {
        const inspect = node("button", "quiet", "Inspect original");
        inspect.type = "button";
        inspect.onclick = () => actions.inspectSource(event.source_record_id);
        details.append(inspect);
      }
      body.append(details);
      article.append(stamp, body);
      fragment.append(article);
    }
    entries.replaceChildren(fragment);
    entries.dataset.version = version;
    if (state.follow) scroll.scrollTop = scroll.scrollHeight;
    else scroll.scrollTop = top;
  }
}
