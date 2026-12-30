import { tracked } from '@glimmer/tracking';
import { registerDestructor, associateDestroyableChild, isDestroying } from '@ember/destroyable';
import { cancel, scheduleOnce } from '@ember/runloop';
import type { VeneerService } from '@veneer-ts/ember';
import Service, { service } from '@ember/service';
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

const REFRESH_INTERVAL = 8000;
const MAX_HISTORY_PAGES = 10;
const CONVERSATION_QUERY = 'conversation';
const TASK_QUERY = 'task';
type DetailRoute = { id: string; contextId?: string; taskId?: string };
const workspaceReadKeys = {
  work: ['work'] as const,
  agents: ['agents'] as const,
  teams: ['teams'] as const,
  repositories: ['repositories'] as const,
  sandboxTemplates: ['sandbox-templates'] as const,
};
const keys = {
  ...workspaceReadKeys,
  agent: (id: string) => ['agent', id] as const,
  team: (id: string) => ['team', id] as const,
  conversation: (id: string, workItemID = '') =>
    workItemID ? [CONVERSATION_QUERY, id, workItemID] : [CONVERSATION_QUERY, id],
  item: (id: string) => ['item', id],
  tasks: (id: string) => [TASK_QUERY, id] as const,
  task: (id: string, task: string, workItemID: string) => [TASK_QUERY, id, task, workItemID] as const,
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
    if (TaskStatus.valueFor(task.status)?.terminal) {
      finished.set(task.id, task);
    }
  }
  if (!finished.size) {
    return replaceEqualDeep(previous, incoming);
  }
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
    if (!isDestroying(owner)) {
      update(observer.getCurrentResult());
    }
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
  @service declare veneer: VeneerService;
  private readonly client: QueryClient;
  get isServer() {
    return this.veneer.isServer;
  }
  private createClient() {
    return new QueryClient({
      defaultOptions: {
        queries: { enabled: !this.isServer, staleTime: 1500, refetchOnWindowFocus: true },
        mutations: { retry: false },
      },
    });
  }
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
  teams(owner: object) {
    return new Read(owner, this.client, { queryKey: keys.teams, queryFn: () => api.teams() });
  }
  team(owner: object, id: string) {
    return new Read(owner, this.client, { queryKey: keys.team(id), queryFn: () => api.team(id) });
  }
  async refreshConfiguration() {
    await Promise.all([
      this.client.invalidateQueries({ queryKey: keys.teams }),
      this.client.invalidateQueries({ queryKey: ['team'] }),
      this.client.invalidateQueries({ queryKey: keys.repositories }),
      this.client.invalidateQueries({ queryKey: keys.sandboxTemplates }),
    ]);
  }
  repositories(owner: object) {
    return new Read(owner, this.client, {
      queryKey: keys.repositories,
      queryFn: () => api.repositories(),
      refetchInterval: REFRESH_INTERVAL,
    });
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
      queryKey: keys.agent(id),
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
      enabled: !this.isServer && !!id,
      refetchInterval: REFRESH_INTERVAL,
    });
  }
  task(owner: object, id: string, task: string, workItemID: string, dataChanged: () => void) {
    return new Read(
      owner,
      this.client,
      {
        queryKey: keys.task(id, task, workItemID),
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
    if (cacheDetail) {
      this.client.setQueryData(keys.task(task.context_id, task.id, workItemID), task);
    }
    this.client.setQueryData<InfiniteData<ConversationDetail>>(
      keys.conversation(task.context_id, workItemID),
      (history) => {
        const latest = history?.pages[0];
        if (!history || !latest) {
          return history;
        }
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
        if (!history) {
          return history;
        }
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

  private seedInitialPage() {
    for (const [name, key] of Object.entries(workspaceReadKeys)) {
      this.seedRead(name, key);
    }
    const detail = this.veneer.take<DetailRoute>('detailRoute');
    if (detail) {
      this.seedDetailPage(detail);
    }
  }

  private seedDetailPage({ id, contextId, taskId }: DetailRoute) {
    this.seedRead('item', keys.item(id));
    this.seedRead('team', keys.team(id));
    this.seedRead('agent', keys.agent(id));
    const lanes = this.veneer.take<Record<string, ConversationDetail>>('laneConversations') ?? {};
    for (const [context, page] of Object.entries(lanes)) {
      this.seedConversation(id, context, page);
    }
    if (!contextId) {
      return;
    }
    const conversation = this.veneer.take<ConversationDetail>('conversation');
    if (conversation) {
      this.seedConversation(id, contextId, conversation);
    }
    if (taskId) {
      this.seedRead('task', keys.task(contextId, taskId, id));
    }
  }

  private seedConversation(workItemID: string, contextId: string, page: ConversationDetail) {
    this.client.setQueryData<InfiniteData<ConversationDetail>>(
      keys.conversation(contextId, workItemID),
      { pages: [page], pageParams: [''] },
    );
  }

  private seedRead(name: string, key: readonly string[]) {
    const data = this.veneer.take(name);
    if (data !== undefined && data !== null) {
      this.client.setQueryData(key, data);
    }
  }

  constructor(...args: ConstructorParameters<typeof Service>) {
    super(...args);
    this.client = this.createClient();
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
    this.seedInitialPage();
    this.client.mount();
    registerDestructor(this, () => {
      this.client.unmount();
      this.client.clear();
    });
  }
}
export function loadedTasks(pages: ConversationDetail[] = []): TaskView[] {
  const found = new Map<string, TaskView>();
  for (const page of pages) {
    for (const task of [...page.tasks, ...(page.active_tasks ?? [])]) {
      if (!found.has(task.id)) {
        found.set(task.id, task);
      }
    }
  }
  return [...found.values()];
}
