import { Enum } from '@real-enums/core';
import type { components } from './schema';
import { TaskStatus } from '../status';
import { questionView } from './questions';
import { readTimestamp } from './timestamp';
import { TranscriptKind, TranscriptRole, type TranscriptEntry } from '../transcript-entry';

export type Task = components['schemas']['Task'];
type Message = components['schemas']['Message'];
export type TaskEvent = components['schemas']['TaskEvent'];
export type TaskView = components['schemas']['TaskView'];
type Part = components['schemas']['Part'];
const TIMELINE = 'kagent.dev/a2a/timeline-position';
const TASK_CREATED = 'kagent.dev/a2a/task-created-at';
const PART_TYPE = 'kagent.dev/a2a/part-type';
const THOUGHT = 'kagent.dev/a2a/thought';
const SYSTEM_SPEAKER = 'briquettes/speaker';
const MAX_TRANSCRIPT_BYTES = 16 * 1024 * 1024;
const encoder = new TextEncoder();

export class AgentMessageRole extends Enum {
  static readonly User = AgentMessageRole.of('ROLE_USER', TranscriptRole.User);
  static readonly Agent = AgentMessageRole.of('ROLE_AGENT', TranscriptRole.Agent);
  static readonly Unspecified = AgentMessageRole.of('ROLE_UNSPECIFIED', TranscriptRole.Unknown);

  constructor(
    value: string,
    readonly speaker: TranscriptRole,
  ) {
    super(value);
  }
}

class ToolPartType extends Enum {
  static readonly Call = ToolPartType.of('function_call');
  static readonly Response = ToolPartType.of('function_response');
}

const agentTaskStatuses = {
  TASK_STATE_SUBMITTED: TaskStatus.Submitted,
  TASK_STATE_WORKING: TaskStatus.Working,
  TASK_STATE_INPUT_REQUIRED: TaskStatus.InputRequired,
  TASK_STATE_AUTH_REQUIRED: TaskStatus.AuthRequired,
  TASK_STATE_COMPLETED: TaskStatus.Completed,
  TASK_STATE_FAILED: TaskStatus.Failed,
  TASK_STATE_CANCELED: TaskStatus.Canceled,
  TASK_STATE_REJECTED: TaskStatus.Rejected,
  TASK_STATE_UNSPECIFIED: TaskStatus.Unspecified,
} satisfies Record<Task['status']['state'], TaskStatus>;

export function agentTaskStatus(state: Task['status']['state']) {
  return Object.hasOwn(agentTaskStatuses, state)
    ? agentTaskStatuses[state]
    : TaskStatus.Unspecified;
}

function toolData(part: Part): object | undefined {
  const type = part.metadata?.[PART_TYPE];
  if (typeof type !== 'string' || !ToolPartType.valueFor(type)) {
    return undefined;
  }
  return part.data && typeof part.data === 'object' ? part.data : undefined;
}

function attachmentText(part: Part): string {
  if (!part.url) {
    return part.raw
      ? `\nInline attachment: ${part.filename ?? ''} (${part.mediaType ?? ''})\n`
      : '';
  }
  try {
    const url = new URL(part.url);
    if (['https:', 'http:'].includes(url.protocol)) {
      return `\nAttachment: ${part.filename ?? ''}\n${url.href}\n`;
    }
  } catch {
    /* Unsupported attachment URL. */
  }
  return '';
}

function partText(part: Part): string {
  if (part.text !== undefined) {
    return part.text;
  }
  if (part.data !== undefined) {
    return JSON.stringify(part.data, null, 2);
  }
  return attachmentText(part);
}

function taskTranscript(task: Task): Pick<TaskView, 'entries' | 'content_truncated'> {
  const result: Pick<TaskView, 'entries' | 'content_truncated'> = { entries: [] };
  const seen = new Set<string>();
  const timeline: { index: number; entry: TranscriptEntry; epochMilliseconds: number }[] = [];
  let remaining = MAX_TRANSCRIPT_BYTES;
  const add = ({
    id,
    role,
    kind,
    parts,
    metadata,
  }: {
    id: string;
    role: TranscriptRole;
    kind: TranscriptKind;
    parts: Part[];
    metadata?: Record<string, unknown>;
  }) => {
    if (seen.has(id)) {
      return;
    }
    seen.add(id);
    const position = readTimestamp(metadata?.[TIMELINE]);
    let segment = 0;
    let text = '';
    const append = (
      entryId: string,
      entryKind: TranscriptKind,
      value: string,
      toolName?: string,
    ) => {
      if (!value) {
        return;
      }
      const bytes = encoder.encode(value);
      if (bytes.length > remaining) {
        result.content_truncated = true;
        value = new TextDecoder().decode(bytes.subarray(0, remaining), { stream: true });
      }
      remaining -= encoder.encode(value).length;
      if (!value) {
        return;
      }
      const entry: TranscriptEntry = {
        id: entryId,
        role: role.value,
        kind: entryKind.value,
        text: value,
      };
      if (toolName) {
        entry.tool_name = toolName;
      }
      if (position) {
        entry.created_at = position.raw;
        timeline.push({
          index: result.entries.length,
          entry,
          epochMilliseconds: position.epochMilliseconds,
        });
      }
      result.entries.push(entry);
    };
    const flush = () => {
      const entryId = segment ? `${id}-text-${segment}` : id;
      segment++;
      append(entryId, kind, text);
      text = '';
    };
    parts.forEach((part, index) => {
      if (part.metadata?.[THOUGHT]) {
        return;
      }
      const tool = toolData(part);
      if (!tool) {
        text += partText(part);
        return;
      }
      if (text) {
        flush();
      }
      const name = (tool as { name?: unknown }).name;
      append(
        `${id}-tool-${index}`,
        TranscriptKind.Tool,
        JSON.stringify(tool, null, 2),
        typeof name === 'string' ? name.trim() : undefined,
      );
    });
    flush();
  };
  const addMessage = (message: Message, id: string) => {
    const role = AgentMessageRole.valueFor(message.role) ?? AgentMessageRole.Unspecified;
    if (
      role === AgentMessageRole.User &&
      message.metadata?.[SYSTEM_SPEAKER] === TranscriptRole.System.value
    ) {
      return;
    }
    add({
      id,
      role: role.speaker,
      kind: TranscriptKind.Message,
      parts: message.parts,
      metadata: message.metadata,
    });
  };
  task.history?.forEach((message, index) =>
    addMessage(message, message.messageId || `${task.id}-message-${index}`),
  );
  task.artifacts?.forEach((artifact, index) =>
    add({
      id: `${task.id}-artifact-${artifact.artifactId || index}`,
      role: TranscriptRole.Agent,
      kind: TranscriptKind.Artifact,
      parts: artifact.parts,
      metadata: artifact.metadata,
    }),
  );
  if (task.status.message) {
    addMessage(task.status.message, task.status.message.messageId || `${task.id}-status`);
  }
  // Timestamped entries change places within their original slots.
  const positions = timeline.map(({ index }) => index);
  timeline.sort((a, b) => a.epochMilliseconds - b.epochMilliseconds);
  timeline.forEach(({ entry }, index) => {
    result.entries[positions[index]] = entry;
  });
  return result;
}

/** Present standard task content without changing task or actual message identities. */
export function taskView(task: Task): TaskView {
  const status = agentTaskStatus(task.status.state);
  const created = readTimestamp(task.metadata?.[TASK_CREATED]);
  const view: TaskView = {
    id: task.id,
    context_id: task.contextId,
    status: status.value,
    ...(created ? { created_at: created.raw } : {}),
    ...taskTranscript(task),
  };
  if (status === TaskStatus.InputRequired) {
    return { ...view, ...questionView(task.status.message?.metadata) };
  }
  return view;
}

function assertTaskEventIdentity(event: TaskEvent, expected: Pick<Task, 'id' | 'contextId'>) {
  const update = event.statusUpdate ?? event.artifactUpdate ?? event.message;
  const source = event.task ?? update;
  const id = event.task ? event.task.id : update?.taskId;
  if (id !== expected.id || source?.contextId !== expected.contextId) {
    throw new Error('Task event identity changed.');
  }
}

function updateArtifacts(
  previous: Task['artifacts'],
  update: NonNullable<TaskEvent['artifactUpdate']>,
) {
  const artifacts = [...(previous ?? [])];
  const index = artifacts.findIndex((a) => a.artifactId === update.artifact.artifactId);
  const old = artifacts[index];
  const artifact =
    update.append && old
      ? { ...old, ...update.artifact, parts: [...old.parts, ...update.artifact.parts] }
      : update.artifact;
  if (index < 0) {
    artifacts.push(artifact);
  } else {
    artifacts[index] = artifact;
  }
  return artifacts;
}

/** Apply a subscription event only when it belongs to the expected task and context. */
export function applyTaskEvent(
  previous: Task | undefined,
  event: TaskEvent,
  expected: Pick<Task, 'id' | 'contextId'>,
): Task | undefined {
  assertTaskEventIdentity(event, expected);
  if (event.task) {
    return event.task;
  }
  if (!previous) {
    return undefined;
  }
  if (event.statusUpdate) {
    return { ...previous, status: event.statusUpdate.status };
  }
  if (event.artifactUpdate) {
    return { ...previous, artifacts: updateArtifacts(previous.artifacts, event.artifactUpdate) };
  }
  return previous;
}
