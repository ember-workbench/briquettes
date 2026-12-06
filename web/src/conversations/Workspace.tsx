import { useEffect, useState } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { useQueryClient, type InfiniteData } from '@tanstack/react-query';
import { ChevronRight, MessageSquare, Plus, Search, Users } from 'lucide-react';
import { api, type ConversationDetail, type ConversationMessage } from '../api/client';
import {
  keys,
  loadedMessages,
  useConversationMessage,
  useConversation,
  useConversations,
  useItem,
  useWork,
} from '../api/query';
import { useMessageEvents } from '../api/events';
import {
  Breadcrumb,
  Empty,
  Failure,
  Loading,
  Modal,
  relativeTime,
  roleNames,
} from '../components/ui';
import { useWorkspace } from '../components/Shell';
import { Composer } from './Composer';
import { useDelivery, withDeliveries, type Delivery } from './Delivery';
import { Transcript } from './Transcript';
import { Team } from './Team';
import { QuestionForm } from './QuestionForm';
import type { components } from '../api/schema';

export function ConversationIndex() {
  const { newConversation } = useWorkspace();
  const conversations = useConversations();
  const work = useWork();
  const [search, setSearch] = useState('');
  const items = (conversations.data?.pages.flatMap((p) => p.items) ?? []).filter((c) =>
    c.name.toLowerCase().includes(search.toLowerCase()),
  );
  useEffect(() => {
    document.title = 'Conversations · Briquettes';
  }, []);
  return (
    <div className="page index-page">
      <div className="page-topline">
        <span className="eyebrow">YOUR WORKSPACE</span>
        <span className="quiet-label">Briquettes</span>
      </div>
      <div className="page-heading">
        <div>
          <h1>
            Conversations<span className="heading-period">.</span>
          </h1>
          <p>Direct the foreman. Keep the whole team in view.</p>
        </div>
        <button className="button primary" onClick={newConversation}>
          <Plus size={17} aria-hidden="true" />
          New conversation
        </button>
      </div>
      <div className="index-toolbar">
        <div className="section-label">
          <MessageSquare size={16} aria-hidden="true" />
          Foreman conversations
        </div>
        <label className="search-field">
          <Search size={16} aria-hidden="true" />
          <input
            aria-label="Search conversations"
            placeholder="Search conversations…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </label>
      </div>
      {conversations.isPending ? (
        <Loading />
      ) : conversations.isError ? (
        <Failure onRetry={() => void conversations.refetch()} />
      ) : items.length ? (
        <div className="conversation-list">
          {items.map((c) => {
            const linked = work.data?.items.find((i) => i.foreman.session_id === c.id);
            return (
              <Link className="conversation-row" to={`/conversations/${c.id}`} key={c.id}>
                <span className="conversation-icon">
                  <MessageSquare size={20} strokeWidth={1.5} aria-hidden="true" />
                </span>
                <span className="conversation-row-main">
                  <strong>{c.name || 'Untitled conversation'}</strong>
                  <span>
                    {linked?.title ?? 'Foreman conversation'}
                    {linked && <span className="repository-inline">{linked.repository.name}</span>}
                  </span>
                </span>
                {c.updated_at && <time dateTime={c.updated_at}>{relativeTime(c.updated_at)}</time>}
                <ChevronRight size={17} aria-hidden="true" />
              </Link>
            );
          })}
        </div>
      ) : (
        <Empty
          icon={<MessageSquare size={32} />}
          title={search ? 'No matching conversations' : 'What are we building?'}
          action={
            !search && (
              <button className="button primary" onClick={newConversation}>
                <Plus size={17} />
                Start a conversation
              </button>
            )
          }
        >
          {search
            ? 'Try a different search.'
            : 'Start with your goal. Your foreman will bring in the right experts and coordinate the work.'}
        </Empty>
      )}
      {conversations.hasNextPage && (
        <button
          className="button secondary load-more"
          disabled={conversations.isFetchingNextPage}
          onClick={() => void conversations.fetchNextPage()}
        >
          Load more conversations
        </button>
      )}
    </div>
  );
}
export function ConversationPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const workHint = new URLSearchParams(location.search).get('work_item_id') ?? '';
  const query = useConversation(id, workHint);
  const client = useQueryClient();
  const [contextOpen, setContextOpen] = useState(false);
  const delivery = useDelivery();
  const [recovery, setRecovery] = useState<Delivery>();
  const [editing, setEditing] = useState<Delivery>();
  const local = delivery.deliveries.filter((d) => d.conversationID === id);
  useEffect(() => setContextOpen(false), [id]);
  const detail = query.data?.pages[0];

  let selectedID = '';
  try {
    selectedID = location.hash.startsWith('#message-')
      ? decodeURIComponent(location.hash.slice(9))
      : '';
  } catch {
    /* Malformed fragments do not prevent conversation access. */
  }
  const selected = useConversationMessage(id, selectedID, workHint);
  const canonicalMessages = loadedMessages(query.data?.pages);
  if (selected.data) {
    const index = canonicalMessages.findIndex((t) => t.id === selected.data.id);
    if (index >= 0) canonicalMessages[index] = selected.data;
    else canonicalMessages.push(selected.data);
  }
  const recoverable = local.find(
    (d) =>
      d.requestID === recovery?.requestID &&
      d.state === 'not-sent' &&
      !canonicalMessages.some((message) =>
        message.entries.some((entry) => entry.role === 'user' && entry.id === d.requestID),
      ),
  );
  useEffect(() => {
    delivery.observe(id, canonicalMessages);
  }, [id, query.data, selected.data, delivery.observe]);
  const messages = withDeliveries(canonicalMessages, local);
  const live = useMessageEvents(id, messages, workHint);
  const itemQuery = useItem(detail?.work_item_id ?? '');
  const item = itemQuery.data;
  const role = detail?.role ?? 'foreman';
  const isForeman = role === 'foreman';
  const waiting = [...messages]
    .reverse()
    .find((t) => t.status === 'input_required' || t.status === 'auth_required');
  const busy =
    !detail ||
    delivery.inFlight ||
    !!detail?.active_incomplete ||
    messages.some((t) => t.status === 'working' || t.status === 'submitted');
  useEffect(() => {
    document.title = `${detail?.name || roleNames[role] || 'Conversation'} · Briquettes`;
  }, [detail?.name, role]);
  const accepted = (message: ConversationMessage) => {
    client.setQueryData(['message', id, message.id, workHint], message);
    client.setQueryData<InfiniteData<ConversationDetail>>(
      keys.conversation(id, workHint),
      (previous) =>
        previous
          ? {
              ...previous,
              pages: previous.pages.map((page, index) =>
                index
                  ? page
                  : {
                      ...page,
                      messages: [...page.messages.filter((t) => t.id !== message.id), message],
                    },
              ),
            }
          : previous,
    );
    navigate({ pathname: `/conversations/${id}`, search: location.search }, { replace: true });
    void client.invalidateQueries({ queryKey: ['message', id, message.id] });
    void client.invalidateQueries({ queryKey: keys.conversation(id) });
    void client.invalidateQueries({ queryKey: keys.conversations });
  };
  const send = async (text: string) => {
    const pending =
      editing?.conversationID === id &&
      local.some((d) => d.requestID === editing.requestID && d.state === 'not-sent')
        ? delivery.retry(editing, undefined, text)
        : delivery.send(id, text, workHint);
    setEditing(undefined);
    setRecovery(undefined);
    navigate(
      { pathname: location.pathname, search: location.search },
      { replace: true, state: null },
    );
    await pending;
  };
  const answer = async (value: components['schemas']['QuestionAnswer']) => {
    if (!waiting?.question) return;
    const text = waiting.question.questions
      .map((question, index) => `${question.text}: ${value.answers[index].join(', ')}`)
      .join('\n');
    const message = await api.send(
      id,
      { request_id: crypto.randomUUID(), text, answer: value },
      workHint,
    );
    accepted(message);
  };
  if (query.isPending && !local.length) return <Loading label="Loading conversation" />;
  if (query.isError && !detail && !local.length)
    return (
      <Failure onRetry={() => void query.refetch()}>This conversation could not be loaded</Failure>
    );
  const display = detail ?? { id, name: 'New conversation', role: 'foreman', messages: [] };
  return (
    <div className="conversation-workspace">
      <section className="conversation-main" aria-label="Conversation workspace">
        <header className="workspace-header">
          <Breadcrumb
            section="Conversations"
            to="/conversations"
            title={isForeman ? 'Foreman' : (roleNames[role] ?? role)}
          />
          <div className="workspace-title-row">
            <h1>
              {isForeman
                ? display.name || 'Untitled conversation'
                : roleNames[role] + ' conversation'}
            </h1>
            <button
              className="icon-button context-toggle"
              aria-label="Show connected team"
              onClick={() => setContextOpen(true)}
            >
              <Users size={20} />
            </button>
          </div>
          <div className="workspace-subtitle">
            <span className={`live-indicator ${live === 'live' ? 'live' : ''}`} />
            <span>
              {live === 'live'
                ? 'Live agent updates'
                : live === 'recovering'
                  ? 'Live updates interrupted · checking state'
                  : busy
                    ? 'Connecting to agent updates'
                    : isForeman
                      ? 'Your point of contact'
                      : 'Connected expert'}
            </span>
            {display.work_item_id && (
              <Link to={`/work/${display.work_item_id}`}>
                View work
                <ChevronRight size={13} aria-hidden="true" />
              </Link>
            )}
          </div>
        </header>
        {display.active_incomplete && (
          <p className="inline-warning">
            There are more active requests than this view can load. New messages are paused until
            the active work is resolved.
          </p>
        )}
        {query.isError && (
          <p role="status" className="inline-warning">
            Updates are unavailable. Showing the last loaded conversation.
          </p>
        )}
        {query.hasNextPage && (
          <button
            className="button text-button history-button"
            disabled={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            Load more turns
          </button>
        )}
        {messages.length ? (
          <Transcript
            key={id}
            messages={messages}
            role={role}
            focusTask={selectedID}
            deliveries={local}
            onEdit={(d) => setRecovery({ ...d })}
            onRetry={(d) => void delivery.retry(d)}
            deliveryBlocked={busy || !!waiting?.question || !!waiting?.input_unsupported}
            onCheck={() => void query.refetch()}
            checking={query.isFetching}
          />
        ) : (
          <Empty icon={<span className="foreman-emblem">F</span>} title="Your foreman is ready">
            Describe what you want to accomplish. Start with a question, an idea, or a concrete
            message.
          </Empty>
        )}
        {isForeman ? (
          <>
            <div className="sr-only" role="status">
              {waiting
                ? 'The foreman is waiting for your input.'
                : busy
                  ? 'The foreman is working.'
                  : ''}
            </div>
            {waiting && (
              <div className="waiting-banner">
                {waiting.status === 'auth_required'
                  ? 'The foreman needs authentication. Review its message before continuing.'
                  : 'The foreman is waiting for your input.'}
              </div>
            )}
            {waiting?.question ? (
              <QuestionForm
                key={waiting.question.id}
                request={waiting.question}
                onAnswer={answer}
                disabled={busy}
              />
            ) : waiting?.input_unsupported ? (
              <div className="inline-warning">
                This message needs an input action that this workspace cannot perform. Review its
                message in your agent’s input/approval surface.
              </div>
            ) : (
              <Composer
                key={id}
                conversationId={id}
                onSend={send}
                disabled={busy}
                recovery={recoverable ? recovery : undefined}
                onRecoveryApplied={() => {
                  setEditing(recoverable);
                  setRecovery(undefined);
                }}
                initialDraft={location.state?.initialDraft}
                autoFocus
              />
            )}
          </>
        ) : (
          <div className="readonly-footer">
            <span>Read-only expert conversation</span>
            {item && (
              <Link className="button secondary" to={`/conversations/${item.foreman.session_id}`}>
                Return to foreman
                <ChevronRight size={15} aria-hidden="true" />
              </Link>
            )}
          </div>
        )}
      </section>
      <aside className="context-panel" aria-label="Connected team and work">
        {itemQuery.isError ? (
          <Failure onRetry={() => void itemQuery.refetch()}>Work context unavailable</Failure>
        ) : (
          <Team item={item} foremanID={isForeman ? id : undefined} />
        )}
      </aside>
      <Modal
        open={contextOpen}
        onOpenChange={setContextOpen}
        title="Connected team"
        description="Inspect related conversations and the work they belong to."
      >
        <Team item={item} foremanID={isForeman ? id : undefined} />
      </Modal>
    </div>
  );
}
