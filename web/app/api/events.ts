import { tracked } from '@glimmer/tracking';
import { registerDestructor, associateDestroyableChild } from '@ember/destroyable';
import { agentEvents } from './agent';
import { agentTaskStatus, applyTaskEvent, taskView, type Task, type TaskEvent } from './tasks';
import type Reads from '../services/reads';
import { ConnectionState, TaskStatus } from '../status';

const EVENT_REFRESH_DELAY = 700;
const RECONNECT_DELAY = 2000;
const MAX_RECONNECT_DELAY = 30000;
const MAX_BACKOFF_EXPONENT = 4;
type TaskIdentity = Pick<Task, 'id' | 'contextId'>;

function subscribeToTask(
  identity: TaskIdentity,
  reads: Reads,
  { publish, refresh }: { publish: (state: ConnectionState) => void; refresh: () => void },
) {
  const controller = new AbortController();
  const { signal } = controller;
  let reconnect: ReturnType<typeof setTimeout> | undefined;
  let attempt = 0;

  function publishSnapshot(snapshot?: Task) {
    const view = snapshot && taskView(snapshot);
    if (view) {
      reads.applyLiveTask(view);
    }
    publish(ConnectionState.Live);
    attempt = 0;
    const status = view && TaskStatus.valueFor(view.status);
    if (status?.terminal || status?.waiting) {
      // The view may stop observing this task as soon as the status changes.
      void reads.reconcileTaskUpdates(identity.contextId);
    } else {
      refresh();
    }
  }

  async function receive(): Promise<Task | undefined> {
    let snapshot: Task | undefined;
    try {
      for await (const event of agentEvents<TaskEvent>(
        'SubscribeToTask',
        { id: identity.id },
        signal,
        identity.contextId,
      )) {
        if (signal.aborted) {
          break;
        }
        snapshot = applyTaskEvent(snapshot, event, identity);
        publishSnapshot(snapshot);
      }
    } catch {
      // A broken stream requires a canonical read before reconnecting.
    }
    return snapshot;
  }

  async function connect() {
    if (signal.aborted) {
      return;
    }
    publish(ConnectionState.Connecting);
    const snapshot = await receive();
    if (signal.aborted) {
      return;
    }

    publish(ConnectionState.Recovering);
    await reads.reconcileTaskUpdates(identity.contextId);
    if (signal.aborted) {
      return;
    }
    if (snapshot && !agentTaskStatus(snapshot.status.state).running) {
      publish(ConnectionState.Synced);
      return;
    }

    const delay = Math.min(
      RECONNECT_DELAY * 2 ** Math.min(attempt, MAX_BACKOFF_EXPONENT),
      MAX_RECONNECT_DELAY,
    );
    attempt++;
    reconnect = setTimeout(() => void connect(), delay);
  }

  void connect();
  return () => {
    controller.abort();
    clearTimeout(reconnect);
  };
}

function connectionState(states: ConnectionState[]): ConnectionState {
  if (states.includes(ConnectionState.Recovering)) {
    return ConnectionState.Recovering;
  }
  return states.every((state) => state === ConnectionState.Live || state === ConnectionState.Synced)
    ? ConnectionState.Live
    : ConnectionState.Connecting;
}

/** Observe running tasks for one route and coalesce refreshes of their canonical state. */
export class TaskObservation {
  @tracked state: ConnectionState = ConnectionState.Synced;

  constructor(owner: object, reads: Reads, contextId: string, taskIds: string[]) {
    associateDestroyableChild(owner, this);
    if (!taskIds.length || !contextId) {
      return;
    }

    const states = new Map<string, ConnectionState>(
      taskIds.map((id) => [id, ConnectionState.Connecting]),
    );
    let refreshTimer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      if (refreshTimer !== undefined) {
        return;
      }
      refreshTimer = setTimeout(() => {
        refreshTimer = undefined;
        void reads.reconcileTaskUpdates(contextId);
      }, EVENT_REFRESH_DELAY);
    };

    const stop = taskIds.map((id) =>
      subscribeToTask({ id, contextId }, reads, {
        publish: (state) => {
          states.set(id, state);
          this.state = connectionState([...states.values()]);
        },
        refresh,
      }),
    );
    registerDestructor(this, () => {
      stop.forEach((cancel) => cancel());
      clearTimeout(refreshTimer);
    });
  }
}
