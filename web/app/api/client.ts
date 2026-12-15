import type { components } from './schema';
import { ApiError } from './errors';
import { agentCall } from './agent';
import { HITL, QuestionPayloadType } from './questions';
import { AgentMessageRole, taskView, type TaskEvent } from './tasks';
export type ConversationDetail = components['schemas']['ConversationDetail'];
export type TaskView = components['schemas']['TaskView'];
export type WorkItem = components['schemas']['WorkItem'];
export type ConversationCollection = components['schemas']['ConversationCollection'];
export { ApiError } from './errors';
import {
  listConversations,
  createConversation,
  getConversation,
  getTaskView,
  findWorkItems,
  getWorkItem,
  cancelWorkItem,
} from './generated/sdk.gen';
async function unwrap<T>(
  request: Promise<{ data?: T; error?: unknown; response?: Response }>,
): Promise<T> {
  const result = await request;
  if (!result.response)
    throw result.error instanceof Error ? result.error : new Error('Briquettes could not be reached.');
  if (!result.response.ok) {
    const error = result.error;
    throw new ApiError(
      result.response.status,
      error && typeof error === 'object' && 'message' in error && typeof error.message === 'string'
        ? error.message
        : 'Briquettes could not complete this request.',
    );
  }
  if (result.data === undefined) throw new Error('Briquettes returned an empty response.');
  return result.data;
}
const encoded = (value: string) => encodeURIComponent(value);
function acceptedTask(task: TaskEvent['task'], contextId: string): TaskView {
  if (!task?.id || task.contextId !== contextId || !task.status)
    throw new Error('Task acceptance returned an incomplete response.');
  return taskView(task);
}

function hasAcceptedMessage(task: TaskView): boolean {
  return (
    typeof task.id === 'string' &&
    task.entries.every((entry) => typeof entry.id === 'string' && typeof entry.text === 'string')
  );
}

export function withWorkScope(path: string, workItemID = '') {
  return workItemID
    ? `${path}${path.includes('?') ? '&' : '?'}work_item_id=${encoded(workItemID)}`
    : path;
}
export const api = {
  conversations: (token = '', signal?: AbortSignal) =>
    unwrap(listConversations({ query: { page_token: token }, signal })),
  create: async (request_id: string, name: string) => {
    const conversation = await unwrap(createConversation({ body: { request_id, name } }));
    if (typeof conversation?.id !== 'string' || !conversation.id)
      throw new Error('Conversation creation returned an incomplete response.');
    return conversation;
  },
  conversation: (id: string, token = '', signal?: AbortSignal, workItemID = '') =>
    unwrap(
      getConversation({
        path: { id },
        query: { page_token: token, work_item_id: workItemID || undefined },
        signal,
      }),
    ),
  taskView: (id: string, task: string, signal?: AbortSignal, workItemID = '') =>
    unwrap(
      getTaskView({
        path: { id, taskId: task },
        query: { work_item_id: workItemID || undefined },
        signal,
      }),
    ),
  send: async (
    contextId: string,
    input: {
      messageId: string;
      text: string;
      taskId?: string;
      answer?: components['schemas']['QuestionAnswer'];
    },
  ) => {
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
    const result = await agentCall<TaskEvent>('SendMessage', {
      message,
      configuration: { returnImmediately: true },
    });
    const task = acceptedTask(result.task, contextId);
    if (!input.answer && !hasAcceptedMessage(task))
      throw new Error('Message acceptance returned an incomplete response.');
    return task;
  },
  work: (signal?: AbortSignal) => unwrap(findWorkItems({ signal })),
  item: (id: string, signal?: AbortSignal) => unwrap(getWorkItem({ path: { id }, signal })),
  cancel: (id: string) => unwrap(cancelWorkItem({ path: { id } })),
};
