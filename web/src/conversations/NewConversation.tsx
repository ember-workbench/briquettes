import { useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Breadcrumb } from '../components/ui';
import { Composer, transferDraft } from './Composer';
import { Transcript } from './Transcript';
import { NEW_CONVERSATION, useDelivery, withDeliveries, type Delivery } from './Delivery';

/** NewConversation delays creating a session until the operator sends their first request. */
export function NewConversation() {
  const navigate = useNavigate();
  const delivery = useDelivery();
  const [recovery, setRecovery] = useState<Delivery>();
  const [editing, setEditing] = useState<Delivery>();
  const draft = useRef('');
  const active = useRef(true);
  const local = delivery.deliveries.filter((d) => d.conversationID === NEW_CONVERSATION);
  const recoverable = local.find(
    (d) => d.requestID === recovery?.requestID && d.state === 'not-sent',
  );
  useEffect(() => {
    active.current = true;
    document.title = 'New conversation · Briquettes';
    return () => {
      active.current = false;
    };
  }, []);
  const created = (id: string) => {
    const initialDraft = transferDraft(NEW_CONVERSATION, id, draft.current);
    if (active.current)
      navigate(`/conversations/${id}`, { replace: true, state: { initialDraft } });
  };
  return (
    <div className="conversation-workspace new-conversation-workspace">
      <section className="conversation-main" aria-label="New conversation workspace">
        <header className="workspace-header">
          <Breadcrumb section="Conversations" to="/conversations" title="New conversation" />
        </header>
        {local.length > 0 && (
          <Transcript
            messages={withDeliveries([], local)}
            role="foreman"
            deliveries={local}
            onEdit={(d) => setRecovery({ ...d })}
            onRetry={(d) => void delivery.retry(d, created)}
            deliveryBlocked={delivery.inFlight}
            onCheck={() => navigate('/conversations')}
          />
        )}
        <div className={`new-conversation-body ${local.length ? 'has-messages' : ''}`}>
          {!local.length && (
            <div className="new-conversation-intro">
              <span className="eyebrow">YOUR FOREMAN</span>
              <h1>What are we building?</h1>
              <p>Describe the work. Your foreman will take it from here.</p>
            </div>
          )}
          <Composer
            conversationId={NEW_CONVERSATION}
            onSend={(text) => {
              const pending =
                editing &&
                local.some((d) => d.requestID === editing.requestID && d.state === 'not-sent')
                  ? delivery.retry(editing, created, text)
                  : delivery.send(NEW_CONVERSATION, text, '', created);
              setEditing(undefined);
              setRecovery(undefined);
              return pending;
            }}
            onDraftChange={(text) => {
              draft.current = text;
            }}
            onRecoveryApplied={() => {
              setEditing(recoverable);
              setRecovery(undefined);
            }}
            disabled={delivery.inFlight}
            recovery={recoverable ? recovery : undefined}
            autoFocus
          />
        </div>
      </section>
    </div>
  );
}
