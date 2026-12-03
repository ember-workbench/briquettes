import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { withWorkScope, type ConversationMessage } from './client';
import { keys } from './query';
const EVENT_REFRESH_DELAY = 700;
const RECONNECT_DELAY = 2000;
const MAX_RECONNECT_DELAY = 30000;
type ConnectionState = 'connecting' | 'live' | 'recovering' | 'synced';

/** Observe native messages independently of execution; reconcile before reconnecting. */
export function useMessageEvents(id: string, messages: ConversationMessage[], workItemID = '') {
  const client = useQueryClient();
  const [state, setState] = useState<ConnectionState>('synced');
  const taskIDs = JSON.stringify(
    messages
      .filter((t) => t.status === 'working' || t.status === 'submitted')
      .map((t) => t.id)
      .sort(),
  );
  useEffect(() => {
    const ids = JSON.parse(taskIDs) as string[];
    if (!ids.length || !id) {
      setState('synced');
      return;
    }
    let disposed = false;
    const sources = new Map<string, EventSource>();
    const states = new Map<string, ConnectionState>(ids.map((message) => [message, 'connecting']));
    const retries = new Map<string, number>();
    const timers = new Set<ReturnType<typeof setTimeout>>();
    let refreshTimer: ReturnType<typeof setTimeout> | undefined;
    const publish = () => {
      if (!disposed)
        setState(
          [...states.values()].some((v) => v === 'recovering')
            ? 'recovering'
            : [...states.values()].every((v) => v === 'live')
              ? 'live'
              : 'connecting',
        );
    };
    const reconcile = () =>
      Promise.allSettled([
        client.invalidateQueries({ queryKey: keys.conversation(id) }),
        client.invalidateQueries({ queryKey: ['message', id] }),
        client.invalidateQueries({ queryKey: keys.work }),
      ]);
    const refresh = () => {
      if (refreshTimer) return;
      refreshTimer = setTimeout(() => {
        refreshTimer = undefined;
        void reconcile();
      }, EVENT_REFRESH_DELAY);
    };
    const connect = (message: string) => {
      if (disposed) return;
      states.set(message, 'connecting');
      publish();
      const source = new EventSource(
        withWorkScope(
          `/api/conversations/${encodeURIComponent(id)}/messages/${encodeURIComponent(message)}/events`,
          workItemID,
        ),
      );
      sources.set(message, source);
      let recovering = false;
      source.onopen = () => {
        if (disposed) return;
        retries.set(message, 0);
        states.set(message, 'live');
        publish();
      };
      source.addEventListener('change', refresh);
      const recover = () => {
        if (disposed || recovering) return;
        recovering = true;
        source.close();
        states.set(message, 'recovering');
        publish();
        void reconcile().then(() => {
          if (disposed) return;
          const attempt = retries.get(message) ?? 0;
          retries.set(message, attempt + 1);
          const timer = setTimeout(
            () => {
              timers.delete(timer);
              connect(message);
            },
            Math.min(RECONNECT_DELAY * 2 ** Math.min(attempt, 4), MAX_RECONNECT_DELAY),
          );
          timers.add(timer);
        });
      };
      source.addEventListener('end', recover);
      source.addEventListener('stream-error', recover);
      source.onerror = recover;
    };
    ids.forEach(connect);
    return () => {
      disposed = true;
      sources.forEach((source) => source.close());
      timers.forEach(clearTimeout);
      if (refreshTimer) clearTimeout(refreshTimer);
    };
  }, [id, taskIDs, client, workItemID]);
  return state;
}
