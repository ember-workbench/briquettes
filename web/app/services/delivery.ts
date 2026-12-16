import Service, { service } from '@ember/service';
import { tracked } from '@glimmer/tracking';
import { api, ApiError, type TaskView } from '../api/client';
import { operatorStorageKey } from '../api/operator-session';
import Reads from './reads';
import { DeliveryState, TaskStatus } from '../status';
import {
  findUserEntry,
  TranscriptKind,
  TranscriptRole,
  type TranscriptEntry,
} from '../transcript-entry';

export const NEW_CONVERSATION = 'new-conversation';
const RECOVERY_KEY = 'briquettes:deliveries:v1';
const TITLE_LENGTH = 72;
const DEFINITE_REJECTION_STATUSES = new Set([400, 401, 403, 404, 409, 413, 422, 429]);
export type Delivery = {
  messageID: string;
  contextID: string;
  workHint: string;
  targetTaskID?: string;
  text: string;
  createdAt: string;
  state: DeliveryState;
  explanation?: string;
  creation?: { messageID: string; name: string };
  task?: TaskView;
};
type SendOptions = {
  workHint?: string;
  onCreated?: (id: string) => void;
  targetTaskID?: string;
  retryMessageID?: string;
};
function recovered(): Delivery[] {
  try {
    const values: unknown = JSON.parse(sessionStorage.getItem(operatorStorageKey(RECOVERY_KEY)) ?? '[]');
    if (!Array.isArray(values)) return [];
    return values.flatMap((v) => {
      const state = typeof v?.state === 'string' ? DeliveryState.valueFor(v.state) : undefined;
      if (
        !state ||
        typeof v.messageID !== 'string' ||
        typeof v.contextID !== 'string' ||
        typeof v.text !== 'string' ||
        typeof v.workHint !== 'string' ||
        typeof v.createdAt !== 'string' ||
        (v.explanation && typeof v.explanation !== 'string') ||
        (v.creation &&
          (typeof v.creation.messageID !== 'string' || typeof v.creation.name !== 'string'))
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
  if (!entry || task.entries.some((current) => current.id === entry.id)) return task;
  return { ...task, entries: [entry, ...task.entries] };
}

export default class DeliveryService extends Service {
  @service declare reads: Reads;
  @tracked deliveries: Delivery[] = recovered();
  @tracked inFlight = false;
  private setDeliveries(update: (previous: Delivery[]) => Delivery[]) {
    const next = update(this.deliveries);
    if (next === this.deliveries) return;
    this.deliveries = next;
    try {
      sessionStorage.setItem(
        operatorStorageKey(RECOVERY_KEY),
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
        if (d.messageID !== messageID) return d;
        const canonical = findUserEntry(d.task?.entries, messageID);
        const next = { ...d, ...patch };
        if (canonical) {
          next.state = DeliveryState.Sent;
          next.explanation = undefined;
          if (next.task) next.task = retainUserEntry(next.task, canonical);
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
      this.reads.recordTaskAcceptance(task, delivery.workHint);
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

  private async dispatch(delivery: Delivery, onCreated?: (id: string) => void) {
    if (this.inFlight) return;
    this.inFlight = true;

    this.update(delivery.messageID, {
      text: delivery.text,
      state: DeliveryState.Sending,
      explanation: undefined,
    });
    let contextID = delivery.contextID;
    try {
      if (contextID === NEW_CONVERSATION && delivery.creation) {
        try {
          const conversation = await api.create(
            delivery.creation.messageID,
            delivery.creation.name,
          );
          contextID = conversation.id;
          this.update(delivery.messageID, { contextID });
          void this.reads.refreshConversationList();
          onCreated?.(contextID);
        } catch (error) {
          this.update(delivery.messageID, {
            state: DeliveryState.NotSent,
            explanation: `Conversation creation could not be confirmed. No message was sent. Retry checks the same creation request. ${error instanceof Error ? error.message : ''}`,
          });
          return;
        }
      }
      await this.sendToContext(delivery, contextID);
    } finally {
      this.inFlight = false;
      void this.reads.refreshConversation(contextID);
    }
  }

  async send(
    contextID: string,
    text: string,
    { workHint = '', onCreated, targetTaskID, retryMessageID }: SendOptions = {},
  ) {
    if (this.inFlight) return;
    const retry = this.retryable(contextID, retryMessageID);
    if (retry) {
      await this.dispatch({ ...retry, text }, onCreated);
      return;
    }
    const delivery: Delivery = {
      messageID: crypto.randomUUID(),
      contextID,
      workHint,
      targetTaskID,
      text,
      createdAt: new Date().toISOString(),
      state: DeliveryState.Sending,
      ...(contextID === NEW_CONVERSATION
        ? {
            creation: {
              messageID: crypto.randomUUID(),
              name: text.trim().replace(/\s+/g, ' ').slice(0, TITLE_LENGTH),
            },
          }
        : {}),
    };
    this.setDeliveries((previous) => [...previous, delivery]);
    await this.dispatch(delivery, onCreated);
  }
  observe = (contextID: string, tasks: TaskView[]) => {
    this.setDeliveries((previous) => {
      let changed = false;
      const next = previous.map((d) => {
        if (d.contextID !== contextID) return d;
        const canonical = tasks.find((m) => findUserEntry(m.entries, d.messageID));
        const task = canonical ?? tasks.find((m) => m.id === d.task?.id);
        if (!task) return d;
        const state = canonical ? DeliveryState.Sent : d.state;
        const snapshot = retainUserEntry(task, findUserEntry(d.task?.entries, d.messageID));
        if (state === d.state && JSON.stringify(snapshot) === JSON.stringify(d.task)) return d;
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

  async retry(delivery: Delivery, onCreated?: (id: string) => void) {
    const current = this.retryable(delivery.contextID, delivery.messageID);
    if (current) await this.dispatch(current, onCreated);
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
