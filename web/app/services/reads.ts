import { tracked } from '@glimmer/tracking';
import { registerDestructor, associateDestroyableChild } from '@ember/destroyable';
import Service from '@ember/service';
import {
  QueryClient,
  QueryObserver,
  InfiniteQueryObserver,
  type InfiniteData,
  type QueryObserverOptions,
} from '@tanstack/query-core';
import {
  api,
  ApiError,
  type ConversationDetail,
  type ConversationCollection,
  type TaskView,
} from '../api/client';

const REFRESH_INTERVAL = 8000;
const CONVERSATION_REFRESH_INTERVAL = 15000;
const MAX_HISTORY_PAGES = 10;
export const keys = {
  conversations: ['conversations'] as const,
  work: ['work'] as const,
  conversation: (id: string, workItemID = '') =>
    workItemID ? ['conversation', id, workItemID] : ['conversation', id],
  item: (id: string) => ['item', id],
  tasks: (id: string) => ['task', id] as const,
};
const retryRead = (count: number, error: Error) =>
  count < 1 && (!(error instanceof ApiError) || error.status >= 500);

class Read<T> {
  @tracked data?: T;
  @tracked isPending = true;
  @tracked isError = false;
  readonly observer: QueryObserver<T>;
  constructor(owner: object, service: Reads, options: QueryObserverOptions<T>) {
    this.observer = new QueryObserver(service.client, { retry: retryRead, ...options });
    const update = (result: ReturnType<typeof this.observer.getCurrentResult>) => {
      this.data = result.data;
      this.isPending = result.isPending;
      this.isError = result.isError;
    };
    const unsubscribe = this.observer.subscribe(update);
    update(this.observer.getCurrentResult());
    associateDestroyableChild(owner, this);
    registerDestructor(this, () => {
      unsubscribe();
      this.observer.destroy();
    });
  }
  refetch = () => this.observer.refetch();
}
class History<T extends { next_page_token?: string; refresh_page_token?: string }> {
  @tracked data?: InfiniteData<T>;
  @tracked isPending = true;
  @tracked isError = false;
  @tracked isFetching = false;
  @tracked isSuccess = false;
  @tracked hasNextPage = false;
  @tracked isFetchingNextPage = false;
  readonly observer: InfiniteQueryObserver<T, Error, InfiniteData<T>, readonly unknown[], string>;
  constructor(
    owner: object,
    service: Reads,
    queryKey: readonly unknown[],
    load: (token: string, signal: AbortSignal) => Promise<T>,
    interval = REFRESH_INTERVAL,
    enabled = true,
  ) {
    this.observer = new InfiniteQueryObserver(service.client, {
      queryKey,
      queryFn: ({ pageParam, signal }) =>
        load(
          pageParam ||
            service.client.getQueryData<InfiniteData<T>>(queryKey)?.pages[0]?.refresh_page_token ||
            '',
          signal,
        ),
      initialPageParam: '',
      getNextPageParam: (last, pages) =>
        pages.length < MAX_HISTORY_PAGES ? last.next_page_token || undefined : undefined,
      refetchInterval: interval,
      retry: retryRead,
      enabled,
    });
    const update = (result: ReturnType<typeof this.observer.getCurrentResult>) => {
      this.data = result.data;
      this.isPending = result.isPending;
      this.isError = result.isError;
      this.isFetching = result.isFetching;
      this.isSuccess = result.isSuccess;
      this.hasNextPage = result.hasNextPage;
      this.isFetchingNextPage = result.isFetchingNextPage;
    };
    const unsubscribe = this.observer.subscribe(update);
    update(this.observer.getCurrentResult());
    associateDestroyableChild(owner, this);
    registerDestructor(this, () => {
      unsubscribe();
      this.observer.destroy();
    });
  }
  refetch = () => this.observer.refetch();
  fetchNextPage = () => this.observer.fetchNextPage();
}
export default class Reads extends Service {
  client = new QueryClient({
    defaultOptions: {
      queries: { staleTime: 1500, refetchOnWindowFocus: true },
      mutations: { retry: false },
    },
  });
  conversations(owner: object) {
    return new History<ConversationCollection>(
      owner,
      this,
      keys.conversations,
      api.conversations,
      CONVERSATION_REFRESH_INTERVAL,
    );
  }
  conversation(owner: object, id: string, scope = '') {
    return new History<ConversationDetail>(
      owner,
      this,
      keys.conversation(id, scope),
      (token, signal) => api.conversation(id, token, signal, scope),
      REFRESH_INTERVAL,
      !!id,
    );
  }
  work(owner: object) {
    return new Read(owner, this, {
      queryKey: keys.work,
      queryFn: ({ signal }) => api.work(signal),
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  item(owner: object, id: string) {
    return new Read(owner, this, {
      queryKey: keys.item(id),
      queryFn: ({ signal }) => api.item(id, signal),
      enabled: !!id,
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  task(owner: object, id: string, task: string, scope = '') {
    return new Read(owner, this, {
      queryKey: [...keys.tasks(id), task, scope],
      queryFn: ({ signal }) => api.taskView(id, task, signal, scope),
      enabled: !!id && !!task,
      refetchInterval: REFRESH_INTERVAL,
    });
  }

  recordTaskAcceptance(task: TaskView, scope: string, { cacheDetail = false } = {}) {
    if (cacheDetail)
      this.client.setQueryData([...keys.tasks(task.context_id), task.id, scope], task);
    this.client.setQueryData<InfiniteData<ConversationDetail>>(
      keys.conversation(task.context_id, scope),
      (history) => {
        const latest = history?.pages[0];
        if (!history || !latest) return history;
        const tasks = [...latest.tasks.filter((previous) => previous.id !== task.id), task];
        return { ...history, pages: [{ ...latest, tasks }, ...history.pages.slice(1)] };
      },
    );
  }

  applyLiveTask(task: TaskView) {
    const matches = (previous: TaskView) => previous.id === task.id;
    const replace = (previous: TaskView) => (matches(previous) ? task : previous);
    this.client.setQueriesData<InfiniteData<ConversationDetail>>(
      { queryKey: keys.conversation(task.context_id) },
      (history) => {
        if (!history) return history;
        return {
          ...history,
          pages: history.pages.map((page, index) => {
            const tasks = page.tasks.map(replace);
            if (index === 0 && !page.tasks.some(matches) && !page.active_tasks?.some(matches)) {
              tasks.push(task);
            }
            return { ...page, tasks, active_tasks: page.active_tasks?.map(replace) };
          }),
        };
      },
    );
  }

  refreshConversationList() {
    return this.client.invalidateQueries({ queryKey: keys.conversations });
  }

  async refreshConversation(id: string) {
    await Promise.all([
      this.client.invalidateQueries({ queryKey: keys.conversation(id) }),
      this.refreshConversationList(),
    ]);
  }

  async reconcileTaskUpdates(id: string) {
    await Promise.allSettled([
      this.client.invalidateQueries({ queryKey: keys.conversation(id) }),
      this.client.invalidateQueries({ queryKey: keys.tasks(id) }),
      this.client.invalidateQueries({ queryKey: keys.work }),
    ]);
  }

  constructor(...args: ConstructorParameters<typeof Service>) {
    super(...args);
    this.client.mount();
    registerDestructor(this, () => {
      this.client.unmount();
      this.client.clear();
    });
  }
}
export function loadedTasks(pages: ConversationDetail[] = []): TaskView[] {
  const found = new Map<string, TaskView>();
  for (const page of pages)
    for (const task of [...page.tasks, ...(page.active_tasks ?? [])])
      if (!found.has(task.id)) found.set(task.id, task);
  return [...found.values()];
}
