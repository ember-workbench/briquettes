import { useEffect, useState } from 'react';
import { useQueryClient, type InfiniteData } from '@tanstack/react-query';
import { agentEvents } from './agent';
import { applyTaskEvent, taskView, type Task, type TaskEvent, type TaskView } from './tasks';
import type { ConversationDetail } from './client';
import { keys } from './query';
const EVENT_REFRESH_DELAY = 700;
const RECONNECT_DELAY = 2000;
const MAX_RECONNECT_DELAY = 30000;
const MAX_BACKOFF_EXPONENT = 4;
type ConnectionState = 'connecting' | 'live' | 'recovering' | 'synced';

/** Consume standard task payloads directly and recover canonical state after disconnects. */
export function useTaskEvents(contextId: string, tasks: TaskView[], _workItemID = '') {
  const client = useQueryClient();
  const [state, setState] = useState<ConnectionState>('synced');
  const taskIDs = JSON.stringify(
    tasks
      .filter((t) => t.status === 'working' || t.status === 'submitted')
      .map((t) => t.id)
      .sort(),
  );
  useEffect(() => {
    const ids = JSON.parse(taskIDs) as string[];
    if (!ids.length || !contextId) {
      setState('synced');
      return;
    }
    let disposed = false;
    const controllers = new Set<AbortController>();
    const timers = new Set<ReturnType<typeof setTimeout>>();
    const states = new Map<string, ConnectionState>(ids.map((id) => [id, 'connecting']));
    let refreshTimer: ReturnType<typeof setTimeout> | undefined;
    const publish = () => {
      if (!disposed)
        setState(
          [...states.values()].some((v) => v === 'recovering')
            ? 'recovering'
            : [...states.values()].every((v) => v === 'live' || v === 'synced')
              ? 'live'
              : 'connecting',
        );
    };
    const reconcile = () =>
      Promise.allSettled([
        client.invalidateQueries({ queryKey: keys.conversation(contextId) }),
        client.invalidateQueries({ queryKey: ['task', contextId] }),
        client.invalidateQueries({ queryKey: keys.work }),
      ]);
    const refresh = () => {
      if (!refreshTimer)
        refreshTimer = setTimeout(() => {
          refreshTimer = undefined;
          void reconcile();
        }, EVENT_REFRESH_DELAY);
    };
    const connect = async (taskId: string, attempt = 0) => {
      if (disposed) return;
      const controller = new AbortController();
      controllers.add(controller);
      let snapshot: Task | undefined;
      states.set(taskId, 'connecting');
      publish();
      try {
        for await (const event of agentEvents<TaskEvent>(
          'SubscribeToTask',
          { id: taskId },
          controller.signal,
          contextId,
        )) {
          const info = event.task ?? event.statusUpdate ?? event.artifactUpdate ?? event.message;
          const actualId =
            event.task?.id ??
            event.statusUpdate?.taskId ??
            event.artifactUpdate?.taskId ??
            event.message?.taskId;
          if (!info || actualId !== taskId || info.contextId !== contextId)
            throw new Error('Task event identity changed.');
          snapshot = applyTaskEvent(snapshot, event);
          if (snapshot) {
            const view = taskView(snapshot);
            client.setQueriesData<InfiniteData<ConversationDetail>>(
              { queryKey: keys.conversation(contextId) },
              (previous) =>
                previous
                  ? {
                      ...previous,
                      pages: previous.pages.map((page, index) => ({
                        ...page,
                        tasks: page.tasks.some((t) => t.id === taskId)
                          ? page.tasks.map((t) => (t.id === taskId ? view : t))
                          : index === 0 && !page.active_tasks?.some((t) => t.id === taskId)
                            ? [...page.tasks, view]
                            : page.tasks,
                        active_tasks: page.active_tasks?.map((t) => (t.id === taskId ? view : t)),
                      })),
                    }
                  : previous,
            );
          }
          states.set(taskId, 'live');
          publish();
          attempt = 0;
          refresh();
        }
      } catch {
        if (disposed || controller.signal.aborted) return;
      } finally {
        controllers.delete(controller);
      }
      if (disposed) return;
      states.set(taskId, 'recovering');
      publish();
      await reconcile();
      if (disposed) return;
      if (
        snapshot &&
        snapshot.status.state !== 'TASK_STATE_WORKING' &&
        snapshot.status.state !== 'TASK_STATE_SUBMITTED'
      ) {
        states.set(taskId, 'synced');
        publish();
        return;
      }
      const timer = setTimeout(
        () => {
          timers.delete(timer);
          void connect(taskId, attempt + 1);
        },
        Math.min(
          RECONNECT_DELAY * 2 ** Math.min(attempt, MAX_BACKOFF_EXPONENT),
          MAX_RECONNECT_DELAY,
        ),
      );
      timers.add(timer);
    };
    ids.forEach((id) => void connect(id));
    return () => {
      disposed = true;
      controllers.forEach((c) => c.abort());
      timers.forEach(clearTimeout);
      if (refreshTimer) clearTimeout(refreshTimer);
    };
  }, [contextId, taskIDs, client]);
  return state;
}
