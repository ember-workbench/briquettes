import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { useQueryClient, type InfiniteData } from '@tanstack/react-query';
import { api, ApiError, type ConversationDetail, type ConversationMessage } from '../api/client';
import { keys } from '../api/query';

export const NEW_CONVERSATION = 'new-conversation';
const RECOVERY_KEY = 'briquettes:deliveries:v1';
const TITLE_LENGTH = 72;
const DEFINITE_REJECTION_STATUSES = new Set([400, 401, 403, 404, 409, 413, 422, 429]);
export type DeliveryState = 'sending' | 'sent' | 'not-sent' | 'unconfirmed';
export type Delivery = {
  requestID: string;
  conversationID: string;
  workHint: string;
  text: string;
  createdAt: string;
  state: DeliveryState;
  explanation?: string;
  creation?: { requestID: string; name: string };
  task?: ConversationMessage;
};
export const deliveryLabels: Record<DeliveryState, string> = {
  sending: 'Sending…',
  sent: 'Sent',
  'not-sent': 'Not sent',
  unconfirmed: 'Delivery unconfirmed',
};

function recovered(): Delivery[] {
  try {
    const values: unknown = JSON.parse(sessionStorage.getItem(RECOVERY_KEY) ?? '[]');
    if (!Array.isArray(values)) return [];
    return values
      .filter(
        (v): v is Delivery =>
          v &&
          typeof v.requestID === 'string' &&
          typeof v.conversationID === 'string' &&
          typeof v.text === 'string' &&
          typeof v.workHint === 'string' &&
          typeof v.createdAt === 'string' &&
          (!v.explanation || typeof v.explanation === 'string') &&
          Object.hasOwn(deliveryLabels, v.state) &&
          (!v.creation ||
            (typeof v.creation.requestID === 'string' && typeof v.creation.name === 'string')),
      )
      .map((v) => ({
        ...v,
        // A reload cannot tell whether a request reached the provider.
        task: undefined,
        state: v.state === 'sending' ? 'unconfirmed' : v.state,
      }));
  } catch {
    return [];
  }
}

type DeliveryContext = {
  deliveries: Delivery[];
  inFlight: boolean;
  send: (
    conversationID: string,
    text: string,
    workHint?: string,
    onCreated?: (id: string) => void,
  ) => Promise<void>;
  retry: (delivery: Delivery, onCreated?: (id: string) => void, text?: string) => Promise<void>;
  observe: (conversationID: string, messages: ConversationMessage[]) => void;
};
const Context = createContext<DeliveryContext | null>(null);

export function DeliveryProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  const [deliveries, setDeliveries] = useState(recovered);
  const [inFlight, setInFlight] = useState(false);
  const lock = useRef(false);
  useEffect(() => {
    try {
      sessionStorage.setItem(
        RECOVERY_KEY,
        JSON.stringify(
          deliveries
            .filter((d) => !d.task?.entries.some((e) => e.role === 'user' && e.id === d.requestID))
            .map(({ task, ...d }) => d),
        ),
      );
    } catch {
      // Recovery is best effort; the mounted provider still retains every message.
    }
  }, [deliveries]);
  const update = (requestID: string, patch: Partial<Delivery>) =>
    setDeliveries((previous) =>
      previous.map((d) => {
        if (d.requestID !== requestID) return d;
        const canonical = d.task?.entries.find((e) => e.role === 'user' && e.id === requestID);
        const next = { ...d, ...patch };
        if (canonical) {
          next.state = 'sent';
          next.explanation = undefined;
          if (next.task && !next.task.entries.some((e) => e.id === requestID)) {
            next.task = { ...next.task, entries: [canonical, ...next.task.entries] };
          }
        }
        return next;
      }),
    );
  const dispatch = async (delivery: Delivery, onCreated?: (id: string) => void) => {
    if (lock.current) return;
    lock.current = true;
    setInFlight(true);
    update(delivery.requestID, { text: delivery.text, state: 'sending', explanation: undefined });
    let conversationID = delivery.conversationID;
    try {
      if (conversationID === NEW_CONVERSATION && delivery.creation) {
        try {
          const conversation = await api.create(
            delivery.creation.requestID,
            delivery.creation.name,
          );
          if (!conversation || typeof conversation.id !== 'string' || !conversation.id) {
            throw new Error('Conversation creation returned an incomplete response.');
          }
          conversationID = conversation.id;
          update(delivery.requestID, { conversationID });
          void client.invalidateQueries({ queryKey: keys.conversations });
          onCreated?.(conversationID);
        } catch (error) {
          update(delivery.requestID, {
            state: 'not-sent',
            explanation: `Conversation creation could not be confirmed. No message was sent. Retry checks the same creation request. ${error instanceof Error ? error.message : ''}`,
          });
          return;
        }
      }
      try {
        const task = await api.send(
          conversationID,
          { request_id: delivery.requestID, text: delivery.text },
          delivery.workHint,
        );
        if (
          !task ||
          typeof task.id !== 'string' ||
          !task.id ||
          task.conversation_id !== conversationID ||
          typeof task.status !== 'string' ||
          !Array.isArray(task.entries) ||
          task.entries.some(
            (e) =>
              !e ||
              typeof e.id !== 'string' ||
              typeof e.role !== 'string' ||
              typeof e.kind !== 'string' ||
              typeof e.text !== 'string',
          )
        ) {
          throw new Error('Message acceptance returned an incomplete response.');
        }
        update(delivery.requestID, { state: 'sent', task, explanation: undefined });
        client.setQueryData<InfiniteData<ConversationDetail>>(
          keys.conversation(conversationID, delivery.workHint),
          (previous) =>
            previous
              ? {
                  ...previous,
                  pages: previous.pages.map((page, index) =>
                    index
                      ? page
                      : {
                          ...page,
                          messages: [...page.messages.filter((m) => m.id !== task.id), task],
                        },
                  ),
                }
              : previous,
        );
      } catch (error) {
        // Only definite pre-dispatch rejections are safe to offer for retry.
        const rejected = error instanceof ApiError && DEFINITE_REJECTION_STATUSES.has(error.status);
        update(delivery.requestID, {
          state: rejected ? 'not-sent' : 'unconfirmed',
          explanation: rejected
            ? `${error.message} The agent may be busy. Edit or retry when ready.`
            : 'The response was lost or unavailable. Check again to read the conversation; this never resends your message.',
        });
      }
    } finally {
      lock.current = false;
      setInFlight(false);
      void client.invalidateQueries({ queryKey: keys.conversation(conversationID) });
      void client.invalidateQueries({ queryKey: keys.conversations });
    }
  };
  const send: DeliveryContext['send'] = async (conversationID, text, workHint = '', onCreated) => {
    if (lock.current) return;
    const delivery: Delivery = {
      requestID: crypto.randomUUID(),
      conversationID,
      workHint,
      text,
      createdAt: new Date().toISOString(),
      state: 'sending',
      ...(conversationID === NEW_CONVERSATION
        ? {
            creation: {
              requestID: crypto.randomUUID(),
              name: text.trim().replace(/\s+/g, ' ').slice(0, TITLE_LENGTH),
            },
          }
        : {}),
    };
    setDeliveries((previous) => [...previous, delivery]);
    await dispatch(delivery, onCreated);
  };
  const observe = useCallback((conversationID: string, messages: ConversationMessage[]) => {
    setDeliveries((previous) => {
      let changed = false;
      const next = previous.map((d) => {
        if (d.conversationID !== conversationID) return d;
        const canonical = messages.find((m) =>
          m.entries.some((e) => e.role === 'user' && e.id === d.requestID),
        );
        const task = canonical ?? messages.find((m) => m.id === d.task?.id);
        if (!task) return d;
        const state = canonical ? 'sent' : d.state;
        // Keep already observed text even when a later bounded excerpt omits it.
        const retained = d.task?.entries.find((e) => e.role === 'user' && e.id === d.requestID);
        const snapshot =
          retained && !task.entries.some((e) => e.id === d.requestID)
            ? { ...task, entries: [retained, ...task.entries] }
            : task;
        if (state === d.state && JSON.stringify(snapshot) === JSON.stringify(d.task)) return d;
        changed = true;
        return { ...d, state, task: snapshot, explanation: canonical ? undefined : d.explanation };
      });
      return changed ? next : previous;
    });
  }, []);
  return (
    <Context.Provider
      value={{
        deliveries,
        inFlight,
        send,
        retry: (d, onCreated, text = d.text) =>
          deliveries.find((current) => current.requestID === d.requestID)?.state === 'not-sent'
            ? dispatch({ ...d, text }, onCreated)
            : Promise.resolve(),
        observe,
      }}
    >
      {children}
    </Context.Provider>
  );
}

export function useDelivery() {
  const value = useContext(Context);
  if (!value) throw new Error('DeliveryProvider is required');
  return value;
}

/** Overlay by request/entry identity; equal message text is never a match. */
export function withDeliveries(
  messages: ConversationMessage[],
  deliveries: Delivery[],
): ConversationMessage[] {
  const result = messages.map((m) => ({ ...m, entries: [...m.entries] }));
  for (const d of deliveries) {
    let target =
      result.find((m) => m.entries.some((e) => e.role === 'user' && e.id === d.requestID)) ??
      result.find((m) => m.id === d.task?.id);
    if (!target) {
      target = d.task
        ? { ...d.task, entries: [...d.task.entries] }
        : {
            id: d.requestID,
            conversation_id: d.conversationID,
            entries: [],
            status: 'unspecified',
            created_at: d.createdAt,
          };
      result.push(target);
    }
    if (!target.entries.some((e) => e.role === 'user' && e.id === d.requestID)) {
      const canonical = d.task?.entries.find((e) => e.role === 'user' && e.id === d.requestID);
      target.entries.push(
        canonical ?? {
          id: d.requestID,
          role: 'user',
          kind: 'message',
          text: d.text,
          created_at: d.createdAt,
        },
      );
    }
  }
  return result;
}
