import type { components } from './schema';
import { ApiError } from './errors';
import { agentCall } from './agent';
import { HITL, taskView, type TaskEvent } from './tasks';
export type Conversation = components['schemas']['Conversation'];
export type ConversationDetail = components['schemas']['ConversationDetail'];
export type TaskView = components['schemas']['TaskView'];
export type TranscriptEntry = components['schemas']['TranscriptEntry'];
export type WorkItem = components['schemas']['WorkItem'];
export type ConversationCollection = components['schemas']['ConversationCollection'];
export { ApiError } from './errors';
export async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch(`/api${path}`, {
    ...options,
    headers: { 'Content-Type': 'application/json', ...options.headers },
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new ApiError(response.status, body?.message ?? 'Briquettes could not complete this request.');
  }
  return response.json() as Promise<T>;
}
const encoded = (value: string) => encodeURIComponent(value);
export function withWorkScope(path: string, workItemID = '') {
  return workItemID
    ? `${path}${path.includes('?') ? '&' : '?'}work_item_id=${encoded(workItemID)}`
    : path;
}
export const api = {
  conversations: (token = '', signal?: AbortSignal) =>
    request<ConversationCollection>(`/conversations?page_token=${encoded(token)}`, { signal }),
  create: (request_id: string, name: string) =>
    request<Conversation>('/conversations', {
      method: 'POST',
      body: JSON.stringify({ request_id, name }),
    }),
  conversation: (id: string, token = '', signal?: AbortSignal, workItemID = '') =>
    request<ConversationDetail>(
      withWorkScope(`/conversations/${encoded(id)}?page_token=${encoded(token)}`, workItemID),
      {
        signal,
      },
    ),
  taskView: (id: string, task: string, signal?: AbortSignal, workItemID = '') =>
    request<TaskView>(
      withWorkScope(`/conversations/${encoded(id)}/tasks/${encoded(task)}/view`, workItemID),
      { signal },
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
      role: 'ROLE_USER',
      parts: [{ text: input.text }],
      ...(input.taskId ? { taskId: input.taskId } : {}),
    };
    if (input.answer) {
      message.extensions = [HITL];
      message.metadata = {
        [HITL]: {
          type: 'ask_user_response',
          id: input.answer.question_id,
          answers: input.answer.answers.map((answer) => ({ answer })),
        },
      };
    }
    const result = await agentCall<TaskEvent>('SendMessage', {
      message,
      configuration: { returnImmediately: true },
    });
    if (!result.task?.id || result.task.contextId !== contextId || !result.task.status)
      throw new Error('Task acceptance returned an incomplete response.');
    return taskView(result.task);
  },
  work: (signal?: AbortSignal) =>
    request<components['schemas']['WorkItemCollection']>('/work-items', { signal }),
  item: (id: string, signal?: AbortSignal) =>
    request<WorkItem>(`/work-items/${encoded(id)}`, { signal }),
  cancel: (id: string) =>
    request<{ status: 'cancellation_requested' }>(`/work-items/${encoded(id)}/cancel`, {
      method: 'POST',
    }),
};
