import Service, { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { api, ApiError, type TaskView } from '../api/client';
import { userStorageKey } from '../api/session';
import Reads from './reads';
import { DeliveryState, TaskStatus } from '../status';
import {
  findUserEntry,
  TranscriptKind,
  TranscriptRole,
  type TranscriptEntry,
} from '../transcript-entry';

const RECOVERY_KEY = 'briquettes:deliveries:v1';
const DEFINITE_REJECTION_STATUSES = new Set([400, 401, 403, 404, 409, 413, 422, 429]);
export type Delivery = {
  messageID: string;
  contextID: string;
  workItemID: string;
  targetTaskID?: string;
  text: string;
  createdAt: string;
  state: DeliveryState;
  explanation?: string;
  task?: TaskView;
};
type SendOptions = {
  workItemID: string;
  targetTaskID?: string;
  retryMessageID?: string;
};
function recovered(): Delivery[] {
  try {
    const values: unknown = JSON.parse(
      sessionStorage.getItem(userStorageKey(RECOVERY_KEY)) ?? '[]',
    );
    if (!Array.isArray(values)) {
      return [];
    }
    return values.flatMap((v) => {
      const state = typeof v?.state === 'string' ? DeliveryState.valueFor(v.state) : undefined;
      if (
        !state ||
        typeof v.messageID !== 'string' ||
        typeof v.contextID !== 'string' ||
        typeof v.text !== 'string' ||
        typeof v.workItemID !== 'string' ||
        !v.workItemID ||
        typeof v.createdAt !== 'string' ||
        (v.explanation && typeof v.explanation !== 'string')
      ) {
        return [];
      }
      return [
        {
          ...v,
          // A reload cannot tell whether a request reached the provider.
          task: undefined,
          state: state === DeliveryState.Sending ? DeliveryState.Unconfirmed : state,
        },
      ];
    });
  } catch {
    return [];
  }
}

function retainUserEntry(task: TaskView, entry?: TranscriptEntry): TaskView {
  // A later bounded excerpt can omit an entry already observed for this message.
  if (!entry || task.entries.some((current) => current.id === entry.id)) {
    return task;
  }
  return { ...task, entries: [entry, ...task.entries] };
}

export default class DeliveryService extends Service {
  @service declare reads: Reads;
  @tracked deliveries: Delivery[] = recovered();
  @tracked inFlight = false;
  private setDeliveries(update: (previous: Delivery[]) => Delivery[]) {
    const next = update(this.deliveries);
    if (next === this.deliveries) {
      return;
    }
    this.deliveries = next;
    try {
      sessionStorage.setItem(
        userStorageKey(RECOVERY_KEY),
        JSON.stringify(
          this.deliveries
            .filter((d) => !findUserEntry(d.task?.entries, d.messageID))
            .map(({ task, state, ...d }) => ({ ...d, state: state.value })),
        ),
      );
    } catch {
      /* Recovery remains available in this service when storage is blocked. */
    }
  }
  private update(messageID: string, patch: Partial<Delivery>) {
    this.setDeliveries((previous) =>
      previous.map((d) => {
        if (d.messageID !== messageID) {
          return d;
        }
        const canonical = findUserEntry(d.task?.entries, messageID);
        const next = { ...d, ...patch };
        if (canonical) {
          next.state = DeliveryState.Sent;
          next.explanation = undefined;
          if (next.task) {
            next.task = retainUserEntry(next.task, canonical);
          }
        }
        return next;
      }),
    );
  }

  private async sendToContext(delivery: Delivery, contextID: string) {
    try {
      const task = await api.send(contextID, {
        messageId: delivery.messageID,
        text: delivery.text,
        taskId: delivery.targetTaskID,
      });
      this.update(delivery.messageID, { state: DeliveryState.Sent, task, explanation: undefined });
      this.reads.recordTaskAcceptance(task, delivery.workItemID);
    } catch (error) {
      // Only definite pre-dispatch rejections are safe to offer for retry.
      const rejected = error instanceof ApiError && DEFINITE_REJECTION_STATUSES.has(error.status);
      this.update(delivery.messageID, {
        state: rejected ? DeliveryState.NotSent : DeliveryState.Unconfirmed,
        explanation: rejected
          ? `${error.message} The agent may be busy. Edit or retry when ready.`
          : 'The response was lost or unavailable. Check again to read the conversation; this never resends your message.',
      });
    }
  }

  private async dispatch(delivery: Delivery) {
    if (this.inFlight) {
      return;
    }
    this.inFlight = true;

    this.update(delivery.messageID, {
      text: delivery.text,
      state: DeliveryState.Sending,
      explanation: undefined,
    });
    const contextID = delivery.contextID;
    try {
      await this.sendToContext(delivery, contextID);
    } finally {
      this.inFlight = false;
      void this.reads.refreshConversation(contextID);
    }
  }

  async send(
    contextID: string,
    text: string,
    { workItemID, targetTaskID, retryMessageID }: SendOptions,
  ) {
    const retry = this.retryable(contextID, retryMessageID);
    if (retry) {
      await this.dispatch({ ...retry, text });
      return;
    }
    const delivery: Delivery = {
      messageID: crypto.randomUUID(),
      contextID,
      workItemID,
      targetTaskID,
      text,
      createdAt: new Date().toISOString(),
      state: this.inFlight ? DeliveryState.NotSent : DeliveryState.Sending,
      explanation: this.inFlight
        ? 'Another message is being sent. Retry to send this message.'
        : undefined,
    };
    this.setDeliveries((previous) => [...previous, delivery]);
    if (!this.inFlight) {
      await this.dispatch(delivery);
    }
  }
  observe = (contextID: string, tasks: TaskView[]) => {
    this.setDeliveries((previous) => {
      let changed = false;
      const next = previous.map((d) => {
        if (d.contextID !== contextID) {
          return d;
        }
        const canonical = tasks.find((m) => findUserEntry(m.entries, d.messageID));
        const task = canonical ?? tasks.find((m) => m.id === d.task?.id);
        if (!task) {
          return d;
        }
        const state = canonical ? DeliveryState.Sent : d.state;
        const snapshot = retainUserEntry(task, findUserEntry(d.task?.entries, d.messageID));
        if (state === d.state && JSON.stringify(snapshot) === JSON.stringify(d.task)) {
          return d;
        }
        changed = true;
        return { ...d, state, task: snapshot, explanation: canonical ? undefined : d.explanation };
      });
      return changed ? next : previous;
    });
  };
  retryable(contextID: string, messageID?: string) {
    return this.deliveries.find(
      (current) =>
        current.contextID === contextID &&
        current.messageID === messageID &&
        current.state === DeliveryState.NotSent,
    );
  }

  async retry(delivery: Delivery) {
    const current = this.retryable(delivery.contextID, delivery.messageID);
    if (current) {
      await this.dispatch(current);
    }
  }
}

/** Overlay by request/entry identity; equal message text is never a match. */
export function withDeliveries(tasks: TaskView[], deliveries: Delivery[]): TaskView[] {
  const result = tasks.map((m) => ({ ...m, entries: [...m.entries] }));
  for (const d of deliveries) {
    let target =
      result.find((m) => findUserEntry(m.entries, d.messageID)) ??
      result.find((m) => m.id === d.task?.id);
    if (!target) {
      target = d.task
        ? { ...d.task, entries: [...d.task.entries] }
        : {
            id: d.messageID,
            context_id: d.contextID,
            entries: [],
            status: TaskStatus.Unspecified.value,
            created_at: d.createdAt,
          };
      result.push(target);
    }
    if (!findUserEntry(target.entries, d.messageID)) {
      const canonical = findUserEntry(d.task?.entries, d.messageID);
      target.entries.push(
        canonical ?? {
          id: d.messageID,
          role: TranscriptRole.User.value,
          kind: TranscriptKind.Message.value,
          text: d.text,
          created_at: d.createdAt,
        },
      );
    }
  }
  return result;
}
