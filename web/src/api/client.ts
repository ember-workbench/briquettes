import type { components } from './schema';
export type Conversation = components['schemas']['Conversation'];
export type ConversationDetail = components['schemas']['ConversationDetail'];
export type ConversationMessage = components['schemas']['ConversationMessage'];
export type ConversationEntry = components['schemas']['ConversationEntry'];
export type WorkItem = components['schemas']['WorkItem'];
export type ConversationCollection = components['schemas']['ConversationCollection'];
export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}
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
  message: (id: string, message: string, signal?: AbortSignal, workItemID = '') =>
    request<ConversationMessage>(
      withWorkScope(`/conversations/${encoded(id)}/messages/${encoded(message)}`, workItemID),
      { signal },
    ),
  send: (id: string, input: components['schemas']['ConversationInput'], workItemID = '') =>
    request<ConversationMessage>(
      withWorkScope(`/conversations/${encoded(id)}/messages`, workItemID),
      {
        method: 'POST',
        body: JSON.stringify(input),
      },
    ),
  work: (signal?: AbortSignal) =>
    request<components['schemas']['WorkItemCollection']>('/work-items', { signal }),
  item: (id: string, signal?: AbortSignal) =>
    request<WorkItem>(`/work-items/${encoded(id)}`, { signal }),
  cancel: (id: string) =>
    request<{ status: 'cancellation_requested' }>(`/work-items/${encoded(id)}/cancel`, {
      method: 'POST',
    }),
};
