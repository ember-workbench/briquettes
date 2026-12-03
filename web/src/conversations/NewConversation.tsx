import { useEffect, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../api/client';
import { keys } from '../api/query';
import { Breadcrumb } from '../components/ui';
import { Composer } from './Composer';

const TITLE_LENGTH = 72;
const NEW_DRAFT_ID = 'new-conversation';

/** NewConversation delays creating a session until the operator sends their first request. */
export function NewConversation() {
  const navigate = useNavigate();
  const client = useQueryClient();
  const creation = useRef<{ requestID: string; name: string } | null>(null);
  useEffect(() => {
    document.title = 'New conversation · Briquettes';
  }, []);

  const send = async (text: string) => {
    // Keep both values stable when recovering an uncertain session-creation response.
    creation.current ??= {
      requestID: crypto.randomUUID(),
      name: text.trim().replace(/\s+/g, ' ').slice(0, TITLE_LENGTH),
    };
    const conversation = await api.create(creation.current.requestID, creation.current.name);
    void client.invalidateQueries({ queryKey: keys.conversations });
    try {
      const message = await api.send(conversation.id, { request_id: crypto.randomUUID(), text });
      client.setQueryData(['message', conversation.id, message.id, ''], message);
      navigate(`/conversations/${conversation.id}#message-${encodeURIComponent(message.id)}`, {
        replace: true,
      });
    } catch (error) {
      // Show the real session so the operator can inspect acceptance before retrying.
      navigate(`/conversations/${conversation.id}`, {
        replace: true,
        state: { initialDraft: text, deliveryUnconfirmed: true },
      });
      throw error;
    }
  };

  return (
    <div className="conversation-workspace new-conversation-workspace">
      <section className="conversation-main" aria-label="New conversation workspace">
        <header className="workspace-header">
          <Breadcrumb section="Conversations" to="/conversations" title="New conversation" />
        </header>
        <div className="new-conversation-body">
          <div className="new-conversation-intro">
            <span className="eyebrow">YOUR FOREMAN</span>
            <h1>What are we building?</h1>
            <p>Describe the work. Your foreman will take it from here.</p>
          </div>
          <Composer conversationId={NEW_DRAFT_ID} onSend={send} disabled={false} autoFocus />
        </div>
      </section>
    </div>
  );
}
