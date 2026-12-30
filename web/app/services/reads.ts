import { tracked } from '@glimmer/tracking';
import { registerDestructor, associateDestroyableChild, isDestroying } from '@ember/destroyable';
import { cancel, scheduleOnce } from '@ember/runloop';
import { getOwner } from '@ember/owner';
import Service from '@ember/service';
import type { VeneerRequest } from '@veneer-ts/ssr/ember';
import {
  QueryClient,
  QueryObserver,
  InfiniteQueryObserver,
  replaceEqualDeep,
  type InfiniteData,
  type QueryObserverOptions,
} from '@tanstack/query-core';
import { api, ApiError, type ConversationDetail, type TaskView } from '../api/client';
import { TaskStatus } from '../status';
import { isBrowser } from '../runtime';

const REFRESH_INTERVAL = 8000;
const MAX_HISTORY_PAGES = 10;
const CONVERSATION_QUERY = 'conversation';
const TASK_QUERY = 'task';
const keys = {
  work: ['work'] as const,
  agents: ['agents'] as const,
  teams: ['teams'] as const,
  repositories: ['repositories'] as const,
  sandboxTemplates: ['sandbox-templates'] as const,
  conversation: (id: string, workItemID = '') =>
    workItemID ? [CONVERSATION_QUERY, id, workItemID] : [CONVERSATION_QUERY, id],
  item: (id: string) => ['item', id],
  tasks: (id: string) => [TASK_QUERY, id] as const,
};
const workspaceReadKeys = {
  work: keys.work,
  agents: keys.agents,
  teams: keys.teams,
  repositories: keys.repositories,
  sandboxTemplates: keys.sandboxTemplates,
};
const retryRead = (count: number, error: Error) =>
  count < 1 && (!(error instanceof ApiError) || error.status >= 500);

function workspaceProps(service: Service): VeneerRequest['props'] | undefined {
  if (!isBrowser) {
    return (getOwner(service)?.lookup('veneer:request') as VeneerRequest | undefined)?.props;
  }
  const state = document.getElementById('veneer-state')?.textContent;
  if (state) {
    try {
      return (JSON.parse(state) as VeneerRequest | null)?.props;
    } catch {
      // The browser can load its data when no valid page state is available.
    }
  }
  return undefined;
}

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
  @tracked error: unknown;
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
      this.error = result.error;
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
  @tracked error: unknown;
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
      this.error = result.error;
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
      queries: { enabled: isBrowser, staleTime: 1500, refetchOnWindowFocus: true },
      mutations: { retry: false },
    },
  });
  conversation(owner: object, id: string, workItemID: string, dataChanged?: () => void) {
    return new History<ConversationDetail>(
      owner,
      this.client,
      keys.conversation(id, workItemID),
      (token, signal) => api.conversation(workItemID, id, token, signal),
      REFRESH_INTERVAL,
      dataChanged,
    );
  }
  teams(owner: object, dataChanged?: () => void) {
    return new Read(owner, this.client, { queryKey: keys.teams, queryFn: () => api.teams() }, dataChanged);
  }
  team(owner: object, id: string) {
    return new Read(owner, this.client, { queryKey: ['team', id], queryFn: () => api.team(id) });
  }
  async refreshConfiguration() {
    await Promise.all([
      this.client.invalidateQueries({ queryKey: keys.teams }),
      this.client.invalidateQueries({ queryKey: ['team'] }),
      this.client.invalidateQueries({ queryKey: keys.repositories }),
      this.client.invalidateQueries({ queryKey: keys.sandboxTemplates }),
    ]);
  }
  repositories(owner: object, dataChanged?: () => void) {
    return new Read(owner, this.client, {
      queryKey: keys.repositories,
      queryFn: () => api.repositories(),
      refetchInterval: REFRESH_INTERVAL,
    }, dataChanged);
  }
  sandboxTemplates(owner: object) {
    return new Read(owner, this.client, {
      queryKey: keys.sandboxTemplates,
      queryFn: () => api.sandboxTemplates(),
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  agents(owner: object) {
    return new Read(owner, this.client, {
      queryKey: keys.agents,
      queryFn: ({ signal }) => api.agents(signal),
    });
  }
  agent(owner: object, id: string) {
    return new Read(owner, this.client, {
      queryKey: ['agent', id],
      queryFn: ({ signal }) => api.agent(id, signal),
    });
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
  task(owner: object, id: string, task: string, workItemID: string, dataChanged: () => void) {
    return new Read(
      owner,
      this.client,
      {
        queryKey: [...keys.tasks(id), task, workItemID],
        queryFn: ({ signal }) => api.taskView(workItemID, id, task, signal),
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

  recordTaskAcceptance(task: TaskView, workItemID: string, { cacheDetail = false } = {}) {
    if (cacheDetail)
      this.client.setQueryData([...keys.tasks(task.context_id), task.id, workItemID], task);
    this.client.setQueryData<InfiniteData<ConversationDetail>>(
      keys.conversation(task.context_id, workItemID),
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

  async refreshConversation(id: string) {
    await Promise.all([
      this.client.invalidateQueries({ queryKey: keys.conversation(id) }),
      this.client.invalidateQueries({ queryKey: keys.work }),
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
    const props = workspaceProps(this);
    for (const [name, key] of Object.entries(workspaceReadKeys)) {
      if (props?.[name] !== undefined) this.client.setQueryData(key, props[name]);
    }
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
