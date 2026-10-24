import { displayEvents } from "./state.mjs";

const AGENT_ITEM_KINDS = new Set([
  "message",
  "reasoning",
  "command",
  "files",
  "tool",
  "search",
  "plan",
  "error",
]);
const INSPECTION_DEPTH_LIMIT = 12;
const TEMPORAL_FORMAT = "temporal.history";
const SOURCE_AGENT = "codex";
const SOURCE_WORKER = "worker";
const TEXT_ENCODINGS = new Set(["json/plain", "text/plain", "json/protobuf"]);

export function inlineBytes(value) {
  const binary = atob(value);
  return Uint8Array.from(binary, (c) => c.charCodeAt(0));
}
export function decodeInline(value) {
  const text = new TextDecoder("utf-8", { fatal: true }).decode(
    inlineBytes(value),
  );
  if (/[\x00-\x08\x0b\x0c\x0e-\x1f]/.test(text))
    throw new Error("Binary content is not text");
  return text;
}
const parseText = (text) => {
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
};
const printable = (value) => (typeof value === "string" ? value : "");

// Decode only documented byte wrappers. Arbitrary strings, IDs and hashes are
// never guessed to be base64. This is a display copy; originals stay immutable.
export function inspectedValue(value, depth = 0) {
  if (value == null || typeof value !== "object") return value;
  if (depth >= INSPECTION_DEPTH_LIMIT)
    return "[Deeper content available in the original download]";
  if (Array.isArray(value))
    return value.map((v) => inspectedValue(v, depth + 1));
  const result = Object.fromEntries(
    Object.entries(value).map(([k, v]) => [k, inspectedValue(v, depth + 1)]),
  );
  if (typeof value.inline === "string" && typeof value.size === "number") {
    try {
      result.inline = inspectedValue(
        parseText(decodeInline(value.inline)),
        depth + 1,
      );
    } catch {
      result.inline = "[Binary original; use Download original]";
    }
  }
  if (value.encoding === "base64" && typeof value.data === "string") {
    try {
      result.data = inspectedValue(
        parseText(decodeInline(value.data)),
        depth + 1,
      );
      result.encoding = "utf-8";
    } catch {
      result.data = "[Binary output; inspect original]";
    }
  }
  if (
    typeof value.metadata?.encoding === "string" &&
    typeof value.data === "string"
  ) {
    let encoding = value.metadata.encoding;
    try {
      if (!TEXT_ENCODINGS.has(encoding) && !encoding.startsWith("binary/"))
        encoding = decodeInline(encoding);
    } catch {}
    result.metadata = { ...result.metadata, encoding };
    if (TEXT_ENCODINGS.has(encoding)) {
      try {
        result.data = inspectedValue(
          parseText(decodeInline(value.data)),
          depth + 1,
        );
      } catch {
        result.data = "[Undecodable payload; inspect original]";
      }
    } else result.data = "[Binary payload; inspect original]";
  }
  return result;
}

function agentText(value) {
  const parsed = typeof value === "string" ? parseText(value) : value;
  if (
    parsed &&
    typeof parsed === "object" &&
    !Array.isArray(parsed) &&
    typeof parsed.summary === "string"
  ) {
    const parts = [parsed.summary];
    for (const key of ["report", "feedback"])
      if (
        typeof parsed[key] === "string" &&
        parsed[key] &&
        !parts.includes(parsed[key])
      )
        parts.push(parsed[key]);
    if (typeof parsed.approved === "boolean")
      parts.push(
        parsed.approved ? "Review: approved" : "Review: changes requested",
      );
    const commitTitle = parsed.commit_title ?? parsed.commit_message;
    if (typeof commitTitle === "string" && commitTitle)
      parts.push("Commit: " + commitTitle);
    return parts.join("\n\n");
  }
  return typeof value === "string" ? value : "";
}

export function eventPresentation(event) {
  const payload = event.payload ?? {},
    item = payload.item ?? {};
  if (event.source === SOURCE_WORKER && event.type === "session.context") {
    if (payload.source_record_id)
      return {
        label: "Prompt",
        text: "Prompt stored separately. Inspect original to read it.",
        kind: "prompt",
      };
    return typeof payload.prompt === "string"
      ? { label: "Prompt", text: payload.prompt, kind: "prompt" }
      : null;
  }
  if (event.source !== SOURCE_AGENT) return null;
  const [kind, phase] = String(event.type ?? "").split(".");
  if (AGENT_ITEM_KINDS.has(kind)) {
    if (payload.source_record_id)
      return {
        label: kind === "message" ? "Agent" : kind,
        text: "Agent output stored separately. Inspect original to read it.",
        kind:
          kind === "message" || kind === "reasoning" ? "message" : "command",
      };
    if (kind === "message" || kind === "reasoning")
      return typeof item.text === "string"
        ? {
            label: kind === "reasoning" ? "Reasoning" : "Agent",
            text: agentText(item.text),
            kind: "message",
          }
        : null;
    if (kind === "command")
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
    if (kind === "files")
      return {
        label: `Files · ${phase}`,
        text:
          (item.changes ?? [])
            .map((c) => `${c.kind ?? "changed"}  ${c.path ?? ""}`)
            .join("\n") || "File changes available in event details.",
        kind: "files",
      };
    if (kind === "tool") {
      const content = item.result?.content ?? [];
      const text = content
        .filter((c) => c.type === "text" && typeof c.text === "string")
        .map((c) => c.text)
        .join("\n");
      return {
        label: `Tool · ${phase}`,
        text:
          [
            [item.server, item.tool].filter(Boolean).join("/"),
            text || printable(item.error?.message),
          ]
            .filter(Boolean)
            .join("\n") || "Tool call",
        kind: "command",
      };
    }
    if (kind === "search")
      return {
        label: `Search · ${phase}`,
        text:
          printable(item.query) ||
          (item.queries ?? [])
            .filter((q) => typeof q === "string")
            .join("\n") ||
          "Web search",
        kind: "command",
      };
    if (kind === "plan")
      return {
        label: "Plan",
        text:
          (item.items ?? [])
            .map((i) => `${i.completed ? "✓" : "○"} ${i.text ?? ""}`)
            .join("\n") || "Plan updated",
        kind: "message",
      };
    if (kind === "error")
      return {
        label: "Agent error",
        text:
          printable(item.message) ||
          printable(payload.message) ||
          printable(payload.error?.message) ||
          "The agent reported an error. Expand details to inspect.",
        kind: "error",
      };
  }
  if (event.type === "turn.failed")
    return {
      label: "Agent turn failed",
      text:
        printable(payload.error?.message) ||
        printable(payload.message) ||
        "The agent turn failed.",
      kind: "error",
    };
  return null;
}

export function visibleOutput(state) {
  return displayEvents(state).flatMap((event) => {
    const view = eventPresentation(event);
    return view ? [{ event, view }] : [];
  });
}

export function sourcePresentation(detail, event) {
  const record = detail.record ?? {};
  if (record.format === TEMPORAL_FORMAT) {
    if (event.payload?.provider)
      return {
        kind: "structured",
        value: inspectedValue(event.payload.provider),
        notice:
          "Decoded Temporal event. The original is binary protobuf and is available as a download.",
      };
    return {
      kind: "binary",
      notice:
        "This original is a binary Temporal protobuf record. Download it for provider-specific inspection.",
    };
  }
  if (record.body?.inline != null) {
    try {
      const decoded = parseText(decodeInline(record.body.inline));
      return {
        kind: typeof decoded === "string" ? "text" : "structured",
        value: inspectedValue(decoded),
        notice: "",
      };
    } catch {
      return {
        kind: "binary",
        notice:
          "This original contains binary or invalid UTF-8 data. Download original to inspect its bytes.",
      };
    }
  }
  return {
    kind: "binary",
    notice:
      "The original is stored as an artifact. Download it to inspect the complete content.",
  };
}
