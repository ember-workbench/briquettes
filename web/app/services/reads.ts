import { tracked } from '@glimmer/tracking';
import { registerDestructor, associateDestroyableChild, isDestroying } from '@ember/destroyable';
import { cancel, scheduleOnce } from '@ember/runloop';
import Service from '@ember/service';
import {
  QueryClient,
  QueryObserver,
  InfiniteQueryObserver,
  replaceEqualDeep,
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
import { TaskStatus } from '../status';

const REFRESH_INTERVAL = 8000;
const CONVERSATION_REFRESH_INTERVAL = 15000;
const MAX_HISTORY_PAGES = 10;
const CONVERSATION_QUERY = 'conversation';
const TASK_QUERY = 'task';
const keys = {
  conversations: ['conversations'] as const,
  work: ['work'] as const,
  conversation: (id: string, workItemID = '') =>
    workItemID ? [CONVERSATION_QUERY, id, workItemID] : [CONVERSATION_QUERY, id],
  item: (id: string) => ['item', id],
  tasks: (id: string) => [TASK_QUERY, id] as const,
};
const retryRead = (count: number, error: Error) =>
  count < 1 && (!(error instanceof ApiError) || error.status >= 500);

/** Keep the final task view when another read still reports a nonterminal state. */
export function retainTerminalTask(previous: TaskView | undefined, incoming: TaskView) {
  if (
    previous?.id === incoming.id &&
    previous.context_id === incoming.context_id &&
    TaskStatus.valueFor(previous.status)?.terminal &&
    !TaskStatus.valueFor(incoming.status)?.terminal
  ) {
    return previous;
  }
  return incoming;
}

function shareConversationHistory(
  previous: InfiniteData<ConversationDetail> | undefined,
  incoming: InfiniteData<ConversationDetail>,
) {
  const finished = new Map<string, TaskView>();
  for (const task of loadedTasks(previous?.pages)) {
    if (TaskStatus.valueFor(task.status)?.terminal) finished.set(task.id, task);
  }
  if (!finished.size) return replaceEqualDeep(previous, incoming);
  const retain = (task: TaskView) => retainTerminalTask(finished.get(task.id), task);
  return replaceEqualDeep(previous, {
    ...incoming,
    pages: incoming.pages.map((page) => ({
      ...page,
      tasks: page.tasks.map(retain),
      ...(page.active_tasks ? { active_tasks: page.active_tasks.map(retain) } : {}),
    })),
  });
}

function observeQuery<Result>(
  owner: object,
  observer: { subscribe(listener: () => void): () => void; getCurrentResult(): Result },
  update: (result: Result) => void,
) {
  const sync = () => {
    if (!isDestroying(owner)) update(observer.getCurrentResult());
  };
  let pending: ReturnType<typeof scheduleOnce> | undefined;
  const unsubscribe = observer.subscribe(() => {
    // Subscribing another component can start a shared fetch during rendering.
    pending = scheduleOnce('actions', sync);
  });
  registerDestructor(owner, () => {
    unsubscribe();
    cancel(pending);
  });
  sync();
}

class Read<T> {
  @tracked data?: T;
  @tracked isPending = true;
  @tracked isError = false;
  readonly observer: QueryObserver<T>;
  constructor(
    owner: object,
    client: QueryClient,
    options: QueryObserverOptions<T>,
    dataChanged?: () => void,
  ) {
    this.observer = new QueryObserver(client, { retry: retryRead, ...options });
    let data: T | undefined;
    const update = (result: ReturnType<typeof this.observer.getCurrentResult>) => {
      this.isPending = result.isPending;
      this.isError = result.isError;
      if (data !== result.data) {
        this.data = data = result.data;
        dataChanged?.();
      }
    };
    associateDestroyableChild(owner, this);
    observeQuery(this, this.observer, update);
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
    client: QueryClient,
    queryKey: readonly unknown[],
    load: (token: string, signal: AbortSignal) => Promise<T>,
    interval = REFRESH_INTERVAL,
    dataChanged?: () => void,
  ) {
    this.observer = new InfiniteQueryObserver(client, {
      queryKey,
      queryFn: ({ pageParam, signal }) =>
        load(
          pageParam ||
            client.getQueryData<InfiniteData<T>>(queryKey)?.pages[0]?.refresh_page_token ||
            '',
          signal,
        ),
      initialPageParam: '',
      getNextPageParam: (last, pages) =>
        pages.length < MAX_HISTORY_PAGES ? last.next_page_token || undefined : undefined,
      refetchInterval: interval,
      retry: retryRead,
    });
    let data: InfiniteData<T> | undefined;
    const update = (result: ReturnType<typeof this.observer.getCurrentResult>) => {
      this.isPending = result.isPending;
      this.isError = result.isError;
      this.isFetching = result.isFetching;
      this.isSuccess = result.isSuccess;
      this.hasNextPage = result.hasNextPage;
      this.isFetchingNextPage = result.isFetchingNextPage;
      if (data !== result.data) {
        this.data = data = result.data;
        dataChanged?.();
      }
    };
    associateDestroyableChild(owner, this);
    observeQuery(this, this.observer, update);
  }
  refetch = () => this.observer.refetch();
  fetchNextPage = () => this.observer.fetchNextPage();
}
export default class Reads extends Service {
  private readonly client = new QueryClient({
    defaultOptions: {
      queries: { staleTime: 1500, refetchOnWindowFocus: true },
      mutations: { retry: false },
    },
  });
  conversations(owner: object) {
    return new History<ConversationCollection>(
      owner,
      this.client,
      keys.conversations,
      api.conversations,
      CONVERSATION_REFRESH_INTERVAL,
    );
  }
  conversation(owner: object, id: string, scope = '', dataChanged?: () => void) {
    return new History<ConversationDetail>(
      owner,
      this.client,
      keys.conversation(id, scope),
      (token, signal) => api.conversation(id, token, signal, scope),
      REFRESH_INTERVAL,
      dataChanged,
    );
  }
  work(owner: object) {
    return new Read(owner, this.client, {
      queryKey: keys.work,
      queryFn: ({ signal }) => api.work(signal),
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  item(owner: object, id: string) {
    return new Read(owner, this.client, {
      queryKey: keys.item(id),
      queryFn: ({ signal }) => api.item(id, signal),
      enabled: !!id,
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  task(owner: object, id: string, task: string, scope: string, dataChanged: () => void) {
    return new Read(
      owner,
      this.client,
      {
        queryKey: [...keys.tasks(id), task, scope],
        queryFn: ({ signal }) => api.taskView(id, task, signal, scope),
        refetchInterval: REFRESH_INTERVAL,
      },
      dataChanged,
    );
  }

  async refreshWorkItem(id: string) {
    await Promise.all([
      this.client.invalidateQueries({ queryKey: keys.item(id) }),
      this.client.invalidateQueries({ queryKey: keys.work }),
    ]);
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
    this.client.setQueriesData<TaskView>(
      { queryKey: [...keys.tasks(task.context_id), task.id] },
      (previous) => (previous ? task : previous),
    );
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
    this.client.setQueryDefaults([CONVERSATION_QUERY], {
      structuralSharing: (previous, incoming) =>
        shareConversationHistory(
          previous as InfiniteData<ConversationDetail> | undefined,
          incoming as InfiniteData<ConversationDetail>,
        ),
    });
    this.client.setQueryDefaults([TASK_QUERY], {
      structuralSharing: (previous, incoming) =>
        replaceEqualDeep(
          previous,
          retainTerminalTask(previous as TaskView | undefined, incoming as TaskView),
        ),
    });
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
