import type { components } from './schema';

export type Task = components['schemas']['Task'];
export type Message = components['schemas']['Message'];
export type TaskEvent = components['schemas']['TaskEvent'];
export type TaskView = components['schemas']['TaskView'];
type Entry = components['schemas']['TranscriptEntry'];
type Part = components['schemas']['Part'];
export const HITL = 'https://kagent.dev/extensions/hitl/v1';
const TIMELINE = 'kagent.dev/a2a/timeline-position';
const TASK_CREATED = 'kagent.dev/a2a/task-created-at';
const PART_TYPE = 'kagent.dev/a2a/part-type';
const THOUGHT = 'kagent.dev/a2a/thought';
const SYSTEM_SPEAKER = 'briquettes/speaker';
const MAX_QUESTIONS = 32;
const MAX_QUESTION_ID_BYTES = 4096;
const MAX_QUESTION_BYTES = 65536;
const MAX_TRANSCRIPT_BYTES = 16 * 1024 * 1024;
const encoder = new TextEncoder();

/** Present standard task content without changing task or actual message identities. */
export function taskView(task: Task): TaskView {
  const states: Record<string, TaskView['status']> = {
    TASK_STATE_SUBMITTED: 'submitted',
    TASK_STATE_WORKING: 'working',
    TASK_STATE_INPUT_REQUIRED: 'input_required',
    TASK_STATE_AUTH_REQUIRED: 'auth_required',
    TASK_STATE_COMPLETED: 'completed',
    TASK_STATE_FAILED: 'failed',
    TASK_STATE_CANCELED: 'canceled',
    TASK_STATE_REJECTED: 'rejected',
  };
  const result: TaskView = {
    id: task.id,
    context_id: task.contextId,
    status: states[task.status.state] ?? 'unspecified',
    entries: [],
  };
  const created = task.metadata?.[TASK_CREATED];
  if (timestamp(created)) result.created_at = created as string;
  const seen = new Set<string>();
  let remaining = MAX_TRANSCRIPT_BYTES;
  const add = (
    id: string,
    role: string,
    kind: string,
    parts: Part[],
    metadata?: Record<string, unknown>,
  ) => {
    if (seen.has(id)) return;
    seen.add(id);
    let segment = 0;
    let text = '';
    const append = (entryId: string, entryKind: string, value: string, toolName?: string) => {
      if (!value) return;
      const bytes = encoder.encode(value);
      if (bytes.length > remaining) {
        result.content_truncated = true;
        value = new TextDecoder().decode(bytes.subarray(0, remaining), { stream: true });
      }
      remaining -= encoder.encode(value).length;
      if (!value) return;
      const entry: Entry = { id: entryId, role, kind: entryKind, text: value };
      if (toolName) entry.tool_name = toolName;
      if (timestamp(metadata?.[TIMELINE])) entry.created_at = metadata![TIMELINE] as string;
      result.entries.push(entry);
    };
    const flush = () => {
      const entryId = segment ? `${id}-text-${segment}` : id;
      segment++;
      append(entryId, kind, text);
      text = '';
    };
    parts.forEach((part, index) => {
      if (part.metadata?.[THOUGHT]) return;
      const toolType = part.metadata?.[PART_TYPE];
      if (
        (toolType === 'function_call' || toolType === 'function_response') &&
        part.data &&
        typeof part.data === 'object'
      ) {
        if (text) flush();
        const name = (part.data as { name?: unknown }).name;
        append(
          `${id}-tool-${index}`,
          'tool',
          JSON.stringify(part.data, null, 2),
          typeof name === 'string' ? name.trim() : undefined,
        );
      } else if (part.text !== undefined) text += part.text;
      else if (part.data !== undefined) text += JSON.stringify(part.data, null, 2);
      else if (part.url) {
        try {
          const url = new URL(part.url);
          if (['https:', 'http:'].includes(url.protocol))
            text += `\nAttachment: ${part.filename ?? ''}\n${url.href}\n`;
        } catch {
          /* Unsupported attachment URL. */
        }
      } else if (part.raw)
        text += `\nInline attachment: ${part.filename ?? ''} (${part.mediaType ?? ''})\n`;
    });
    flush();
  };
  const addMessage = (message: Message, id: string) => {
    if (message.role === 'ROLE_USER' && message.metadata?.[SYSTEM_SPEAKER] === 'system') return;
    add(
      id,
      message.role === 'ROLE_USER' ? 'user' : message.role === 'ROLE_AGENT' ? 'agent' : 'unknown',
      'message',
      message.parts,
      message.metadata,
    );
  };
  task.history?.forEach((message, index) =>
    addMessage(message, message.messageId || `${task.id}-message-${index}`),
  );
  task.artifacts?.forEach((artifact, index) =>
    add(
      `${task.id}-artifact-${artifact.artifactId || index}`,
      'agent',
      'artifact',
      artifact.parts,
      artifact.metadata,
    ),
  );
  if (task.status.message)
    addMessage(task.status.message, task.status.message.messageId || `${task.id}-status`);
  const positions: number[] = [];
  const positioned = result.entries.filter((entry, index) => {
    if (!entry.created_at) return false;
    positions.push(index);
    return true;
  });
  positioned.sort((a, b) => Date.parse(a.created_at!) - Date.parse(b.created_at!));
  positions.forEach((index, i) => {
    result.entries[index] = positioned[i];
  });
  if (result.status === 'input_required') {
    const payload = task.status.message?.metadata?.[HITL] as
      | {
          type?: string;
          id?: string;
          questions?: { question: string; choices?: string[]; multiple: boolean }[];
        }
      | undefined;
    if (
      payload?.type === 'ask_user_request' &&
      typeof payload.id === 'string' &&
      encoder.encode(payload.id).length <= MAX_QUESTION_ID_BYTES &&
      Array.isArray(payload.questions) &&
      payload.questions.length > 0 &&
      payload.questions.length <= MAX_QUESTIONS &&
      payload.questions.every(
        (q) =>
          q &&
          typeof q.question === 'string' &&
          typeof q.multiple === 'boolean' &&
          (q.choices === undefined ||
            (Array.isArray(q.choices) && q.choices.every((c) => typeof c === 'string'))),
      ) &&
      encoder.encode(JSON.stringify(payload)).length <= MAX_QUESTION_BYTES
    ) {
      result.question = {
        id: payload.id,
        questions: payload.questions.map((q) => ({
          text: q.question,
          choices: q.choices ?? [],
          multiple: q.multiple,
        })),
      };
    } else if (payload) result.input_unsupported = true;
  }
  return result;
}

/** Apply native artifact append/replacement semantics without duplicating task state on the server. */
export function applyTaskEvent(previous: Task | undefined, event: TaskEvent): Task | undefined {
  if (event.task) return event.task;
  if (!previous) return undefined;
  if (event.statusUpdate) {
    if (
      event.statusUpdate.taskId !== previous.id ||
      event.statusUpdate.contextId !== previous.contextId
    )
      throw new Error('Task event identity changed.');
    return { ...previous, status: event.statusUpdate.status };
  }
  if (event.artifactUpdate) {
    const update = event.artifactUpdate;
    if (update.taskId !== previous.id || update.contextId !== previous.contextId)
      throw new Error('Task event identity changed.');
    const artifacts = [...(previous.artifacts ?? [])];
    const index = artifacts.findIndex((a) => a.artifactId === update.artifact.artifactId);
    const old = artifacts[index];
    const artifact =
      update.append && old
        ? { ...old, ...update.artifact, parts: [...old.parts, ...update.artifact.parts] }
        : update.artifact;
    if (index < 0) artifacts.push(artifact);
    else artifacts[index] = artifact;
    return { ...previous, artifacts };
  }
  return previous;
}

// Ignore malformed provider timestamps as the server transcript projection does.
function timestamp(value: unknown): value is string {
  if (typeof value !== 'string') return false;
  const match =
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.exec(value);
  if (!match || !Number.isFinite(Date.parse(value))) return false;
  const [, year, month, day, hour, minute, second] = match.map(Number);
  const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return (
    month >= 1 &&
    month <= 12 &&
    day >= 1 &&
    day <= days[month - 1] &&
    hour < 24 &&
    minute < 60 &&
    second < 60
  );
}
