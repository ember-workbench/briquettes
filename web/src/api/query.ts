import {
  useInfiniteQuery,
  useQuery,
  useQueryClient,
  type InfiniteData,
} from '@tanstack/react-query';
import {
  api,
  ApiError,
  type ConversationMessage,
  type ConversationDetail,
  type ConversationCollection,
} from './client';
export const REFRESH_INTERVAL = 8000;
const CONVERSATION_REFRESH_INTERVAL = 15000;
const MAX_HISTORY_PAGES = 10;
export const keys = {
  conversations: ['conversations'] as const,
  work: ['work'] as const,
  conversation: (id: string, workItemID = '') =>
    workItemID ? (['conversation', id, workItemID] as const) : (['conversation', id] as const),
  item: (id: string) => ['item', id] as const,
};
const retryRead = (count: number, error: Error) =>
  count < 1 && (!(error instanceof ApiError) || error.status >= 500);
export function useConversations() {
  const client = useQueryClient();
  return useInfiniteQuery({
    queryKey: keys.conversations,
    queryFn: ({ pageParam, signal }) =>
      api.conversations(
        pageParam ||
          client.getQueryData<InfiniteData<ConversationCollection>>(keys.conversations)?.pages[0]
            ?.refresh_page_token ||
          '',
        signal,
      ),
    initialPageParam: '',
    getNextPageParam: (last, pages) =>
      pages.length < MAX_HISTORY_PAGES ? last.next_page_token || undefined : undefined,
    refetchInterval: CONVERSATION_REFRESH_INTERVAL,
    retry: retryRead,
  });
}
export function useConversation(id: string, workItemID = '') {
  const client = useQueryClient();
  return useInfiniteQuery({
    queryKey: keys.conversation(id, workItemID),
    queryFn: ({ pageParam, signal }) =>
      api.conversation(
        id,
        pageParam ||
          client.getQueryData<InfiniteData<ConversationDetail>>(keys.conversation(id, workItemID))
            ?.pages[0]?.refresh_page_token ||
          '',
        signal,
        workItemID,
      ),
    initialPageParam: '',
    getNextPageParam: (last, pages) =>
      pages.length < MAX_HISTORY_PAGES ? last.next_page_token || undefined : undefined,
    enabled: !!id,
    refetchInterval: REFRESH_INTERVAL,
    retry: retryRead,
  });
}
export function useWork() {
  return useQuery({
    queryKey: keys.work,
    queryFn: ({ signal }) => api.work(signal),
    refetchInterval: REFRESH_INTERVAL,
    retry: retryRead,
  });
}
export function useItem(id: string) {
  return useQuery({
    queryKey: keys.item(id),
    queryFn: ({ signal }) => api.item(id, signal),
    enabled: !!id,
    refetchInterval: REFRESH_INTERVAL,
    retry: retryRead,
  });
}

export function loadedMessages(pages: ConversationDetail[] = []): ConversationMessage[] {
  const found = new Map<string, ConversationMessage>();
  for (const page of pages) {
    for (const message of [...page.messages, ...(page.active_messages ?? [])]) {
      if (!found.has(message.id)) found.set(message.id, message);
    }
  }
  return [...found.values()];
}
export function useConversationMessage(id: string, message: string, workItemID = '') {
  return useQuery({
    queryKey: ['message', id, message, workItemID],
    queryFn: ({ signal }) => api.message(id, message, signal, workItemID),
    enabled: !!id && !!message,
    retry: retryRead,
    refetchInterval: REFRESH_INTERVAL,
  });
}
