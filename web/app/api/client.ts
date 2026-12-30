import type { components } from './schema';
import { ApiError } from './errors';
import './session';
import { agentCall } from './agent';
import { HITL, QuestionPayloadType } from './questions';
import { AgentMessageRole, taskView, type TaskEvent } from './tasks';
export type ConversationDetail = components['schemas']['ConversationDetail'];
export type TaskView = components['schemas']['TaskView'];
export type WorkItem = components['schemas']['WorkItem'];
export { ApiError } from './errors';
import {
  listAgents,
  getAgent,
  createWorkItem,
  listRepositories,
  listSandboxTemplates,
  listTeams,
  getTeam,
  createTeam,
  updateTeam,
  assignRepository,
  getWorkItemConversation,
  getWorkItemTaskView,
  findWorkItems,
  getWorkItem,
  cancelWorkItem,
  completeWorkItem,
} from './generated/sdk.gen';

function responseErrorMessage(error: unknown): string {
  return error &&
    typeof error === 'object' &&
    'message' in error &&
    typeof error.message === 'string'
    ? error.message
    : 'Briquettes could not complete this request.';
}

async function unwrap<T>(
  request: Promise<{ data?: T; error?: unknown; response?: Response }>,
): Promise<T> {
  const result = await request;
  if (!result.response) {
    throw result.error instanceof Error
      ? result.error
      : new Error('Briquettes could not be reached.');
  }
  if (!result.response.ok) {
    throw new ApiError(result.response.status, responseErrorMessage(result.error));
  }
  if (result.data === undefined) {
    throw new Error('Briquettes returned an empty response.');
  }
  return result.data;
}
function acceptedTask(task: TaskEvent['task'], contextId: string): TaskView {
  if (!task?.id || task.contextId !== contextId || !task.status) {
    throw new Error('Task acceptance returned an incomplete response.');
  }
  return taskView(task);
}

function hasAcceptedMessage(task: TaskView): boolean {
  return (
    typeof task.id === 'string' &&
    task.entries.every((entry) => typeof entry.id === 'string' && typeof entry.text === 'string')
  );
}

type MessageInput = {
  messageId: string;
  text: string;
  taskId?: string;
  answer?: components['schemas']['QuestionAnswer'];
};

function outgoingMessage(contextId: string, input: MessageInput): components['schemas']['Message'] {
  const message: components['schemas']['Message'] = {
    messageId: input.messageId,
    contextId,
    role: AgentMessageRole.User.value,
    parts: [{ text: input.text }],
    ...(input.taskId ? { taskId: input.taskId } : {}),
  };
  if (input.answer) {
    message.extensions = [HITL];
    message.metadata = {
      [HITL]: {
        type: QuestionPayloadType.Response.value,
        id: input.answer.question_id,
        answers: input.answer.answers.map((answer) => ({ answer })),
      },
    };
  }
  return message;
}

export const api = {
  agents: (signal?: AbortSignal) => unwrap(listAgents({ query: { archived: true }, signal })),
  agent: (id: string, signal?: AbortSignal) => unwrap(getAgent({ path: { id }, signal })),
  repositories: () => unwrap(listRepositories()),
  sandboxTemplates: () => unwrap(listSandboxTemplates()),
  teams: () => unwrap(listTeams()),
  team: (id: string) => unwrap(getTeam({ path: { id } })),
  createTeam: (body: components['schemas']['TeamCreation']) => unwrap(createTeam({ body })),
  updateTeam: (id: string, version: number, body: components['schemas']['TeamConfiguration']) =>
    unwrap(updateTeam({ path: { id }, headers: { 'If-Match': '"' + version + '"' }, body })),
  assignRepository: (id: string, version: number, team: string | null, template: string | null) =>
    unwrap(
      assignRepository({
        path: { id },
        headers: { 'If-Match': '"' + version + '"' },
        body: { team_id: team, sandbox_template_id: template },
      }),
    ),
  createWork: (body: {
    request_id: string;
    title: string;
    description: string;
    repository: string;
  }) => unwrap(createWorkItem({ body })),
  conversation: (workItemID: string, id: string, token = '', signal?: AbortSignal) =>
    unwrap(
      getWorkItemConversation({
        query: { page_token: token },
        signal,
        path: { id: workItemID, contextId: id },
      }),
    ),
  taskView: (workItemID: string, id: string, task: string, signal?: AbortSignal) =>
    unwrap(
      getWorkItemTaskView({
        signal,
        path: { id: workItemID, contextId: id, taskId: task },
      }),
    ),
  send: async (contextId: string, input: MessageInput) => {
    const result = await agentCall<TaskEvent>('SendMessage', {
      message: outgoingMessage(contextId, input),
      configuration: { returnImmediately: true },
    });
    const task = acceptedTask(result.task, contextId);
    if (!input.answer && !hasAcceptedMessage(task)) {
      throw new Error('Message acceptance returned an incomplete response.');
    }
    return task;
  },
  work: (signal?: AbortSignal) => unwrap(findWorkItems({ signal })),
  item: (id: string, signal?: AbortSignal) => unwrap(getWorkItem({ path: { id }, signal })),
  complete: (id: string, summary: string) =>
    unwrap(completeWorkItem({ path: { id }, body: summary ? { summary } : undefined })),
  cancel: (id: string, summary: string) =>
    unwrap(cancelWorkItem({ path: { id }, body: summary ? { summary } : undefined })),
};
