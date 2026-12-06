import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Settings, UserRound } from 'lucide-react';
import { CopyText } from './CopyText';
import type { Delivery } from './Delivery';
import { ToolActivity } from './ToolActivity';
import type { ConversationEntry, ConversationMessage } from '../api/client';
import { relativeTime, roleNames, Status } from '../components/ui';

const toolExpansionStorageKey = 'briquettes:tools-expanded';

function savedToolExpansion(): boolean {
  try {
    return localStorage.getItem(toolExpansionStorageKey) === 'true';
  } catch {
    return false;
  }
}

type DeliveryActions = {
  deliveries?: Delivery[];
  onEdit?: (delivery: Delivery) => void;
  onRetry?: (delivery: Delivery) => void;
  onCheck?: () => void;
  deliveryBlocked?: boolean;
  checking?: boolean;
};
function Entry({
  entries,
  role,
  renderTool,
}: {
  entries: ConversationEntry[];
  role: string;
  renderTool: (entry: ConversationEntry) => ReactNode;
}) {
  const first = entries[0];
  const user = first.role === 'user';
  const system = first.role === 'system';
  const agent = first.role === 'agent';
  const sender = system
    ? 'System'
    : user
      ? role === 'foreman'
        ? 'You'
        : 'Foreman'
      : agent
        ? (roleNames[role] ?? role)
        : 'Unknown sender';
  const text = entries
    .filter((entry) => entry.kind !== 'tool')
    .map((entry) => entry.text)
    .join('\n\n');
  return (
    <article
      className={`speaker-entry ${user ? 'entry-user' : system ? 'entry-system' : 'entry-agent'}`}
      aria-label={`${sender} message`}
    >
      <div className="transcript-entry speaker-heading">
        <div
          className={`message-avatar ${system ? 'avatar-system' : user ? 'avatar-user' : `avatar-${role}`}`}
          aria-hidden="true"
        >
          {system ? (
            <Settings size={15} />
          ) : user ? (
            <UserRound size={15} />
          ) : (
            (roleNames[role] ?? role).charAt(0)
          )}
        </div>
        <div className="message-content">
          <div className="message-byline">
            <strong>{sender}</strong>
            {agent && <span className="agent-label">AGENT</span>}
            {first.created_at && (
              <time dateTime={first.created_at}>{relativeTime(first.created_at)}</time>
            )}
            {text && <CopyText text={text} />}
          </div>
        </div>
      </div>
      {entries.map((entry) =>
        entry.kind === 'tool' ? (
          renderTool(entry)
        ) : (
          <div className="message-text markdown" key={entry.id}>
            <ReactMarkdown
              remarkPlugins={[remarkGfm]}
              components={{
                a: ({ children, href }) => (
                  <a href={href} target="_blank" rel="noopener noreferrer">
                    {children}
                  </a>
                ),
              }}
            >
              {entry.text}
            </ReactMarkdown>
          </div>
        ),
      )}
    </article>
  );
}

function TurnState({ value }: { value?: string }) {
  return (
    <div className="turn-state">
      <span className="turn-line" />
      {value && value !== 'unspecified' && (
        <span role="status" aria-live="polite" aria-atomic="true">
          <Status value={value} />
        </span>
      )}
    </div>
  );
}

function DeliveryRecovery({
  delivery,
  onEdit,
  onRetry,
  onCheck,
  deliveryBlocked,
  checking,
}: { delivery: Delivery } & DeliveryActions) {
  return (
    <div className="delivery-state">
      {delivery.explanation && <p>{delivery.explanation}</p>}
      {delivery.state === 'not-sent' && (
        <div className="delivery-actions">
          <button className="text-button" onClick={() => onEdit?.(delivery)}>
            Edit message
          </button>
          <button
            className="text-button"
            disabled={deliveryBlocked}
            onClick={() => onRetry?.(delivery)}
          >
            Retry send
          </button>
        </div>
      )}
      {delivery.state === 'unconfirmed' && (
        <button className="text-button" disabled={checking} onClick={onCheck}>
          {checking ? 'Checking…' : 'Check again'}
        </button>
      )}
    </div>
  );
}

// Keep agent tools and prose under one byline. Caller entries keep individual boundaries.
function speakerGroups(entries: ConversationEntry[]): ConversationEntry[][] {
  const groups: ConversationEntry[][] = [];
  for (const entry of entries) {
    const previous = groups[groups.length - 1];
    if (entry.role === 'agent' && previous?.[0].role === 'agent') previous.push(entry);
    else groups.push([entry]);
  }
  return groups;
}

export function Transcript({
  messages,
  role,
  focusTask = '',
  deliveries = [],
  ...actions
}: {
  messages: ConversationMessage[];
  role: string;
  focusTask?: string;
} & DeliveryActions) {
  const region = useRef<HTMLDivElement>(null);
  const nearEnd = useRef(true);
  const initial = useRef(true);
  const focused = useRef('');
  const [unread, setUnread] = useState(false);
  const [toolsExpanded, setToolsExpanded] = useState(savedToolExpansion);
  const [toolOverrides, setToolOverrides] = useState<Record<string, boolean>>({});
  const setAllTools = (expanded: boolean) => {
    setToolsExpanded(expanded);
    setToolOverrides({});
    try {
      localStorage.setItem(toolExpansionStorageKey, String(expanded));
    } catch {
      // Keep the controls usable when browser storage is unavailable.
    }
  };
  const fingerprint =
    messages
      .map((t) => `${t.id}:${t.status}:${t.entries.map((e) => `${e.id}:${e.text}`).join(',')}`)
      .join('|') + deliveries.map((d) => `${d.requestID}:${d.state}`).join('|');
  const toEnd = () => {
    const el = region.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
      nearEnd.current = true;
      setUnread(false);
    }
  };
  useEffect(() => {
    if (focusTask && focused.current !== focusTask) {
      const target = document.getElementById(`message-${focusTask}`);
      const viewport = region.current;
      if (target && viewport) {
        const bounds = target.getBoundingClientRect();
        const inset = Math.max((viewport.clientHeight - bounds.height) / 2, 0);
        viewport.scrollTop += bounds.top - viewport.getBoundingClientRect().top - inset;
        target.focus({ preventScroll: true });
        focused.current = focusTask;
        initial.current = false;
        nearEnd.current = false;
        return;
      }
    }
    if (initial.current || nearEnd.current) {
      toEnd();
      initial.current = false;
    } else {
      setUnread(true);
    }
  }, [fingerprint, focusTask]);
  const ordered = [...messages].sort((a, b) =>
    a.created_at && b.created_at ? Date.parse(a.created_at) - Date.parse(b.created_at) : 0,
  );
  return (
    <div className="transcript-shell">
      {messages.some((message) => message.entries.some((entry) => entry.kind === 'tool')) && (
        <div className="transcript-tools" role="group" aria-label="Tool display">
          <button className="text-button" onClick={() => setAllTools(true)}>
            Expand all tools
          </button>
          <button className="text-button" onClick={() => setAllTools(false)}>
            Collapse all tools
          </button>
        </div>
      )}
      <div
        ref={region}
        className="transcript"
        role="region"
        aria-label="Conversation transcript"
        tabIndex={0}
        onScroll={() => {
          const el = region.current;
          if (el) {
            nearEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
            if (nearEnd.current) setUnread(false);
          }
        }}
      >
        {ordered.map((message) => (
          <section
            className="message-group"
            id={`message-${message.id}`}
            tabIndex={-1}
            key={message.id}
            aria-label="Conversation turn"
          >
            {message.content_error && <p className="inline-warning">{message.content_error}</p>}
            {message.content_truncated && (
              <p className="history-limit-note">
                {focusTask === message.id ? (
                  'This message exceeds the display limit. A partial transcript is shown.'
                ) : (
                  <>
                    This turn is shortened.{' '}
                    <Link to={`#message-${message.id}`}>Read this turn</Link>
                  </>
                )}
              </p>
            )}
            {speakerGroups(message.entries).map((entries, index, groups) => {
              const last = index === groups.length - 1;
              const delivery =
                entries[0].role === 'user'
                  ? deliveries.find((d) => d.requestID === entries[0].id)
                  : undefined;
              const pending = delivery && delivery.state !== 'sent' ? delivery : undefined;
              const value = pending?.state ?? (last ? message.status : undefined);
              return (
                <Fragment key={entries[0].id}>
                  <Entry
                    entries={entries}
                    role={role}
                    renderTool={(entry) => {
                      const key = JSON.stringify([message.id, entry.id]);
                      return (
                        <ToolActivity
                          key={entry.id}
                          entry={entry}
                          open={toolOverrides[key] ?? toolsExpanded}
                          onOpenChange={(open) =>
                            setToolOverrides((previous) => ({ ...previous, [key]: open }))
                          }
                        />
                      );
                    }}
                  />
                  {(entries[0].role !== 'agent' || last) && <TurnState value={value} />}
                  {pending && pending.state !== 'sending' && (
                    <DeliveryRecovery delivery={pending} {...actions} />
                  )}
                </Fragment>
              );
            })}
            {message.entries.length === 0 && <TurnState value={message.status} />}
          </section>
        ))}
        <div className="sr-only" role="status">
          {unread ? 'New messages available' : ''}
        </div>
      </div>
      {unread && (
        <button className="new-messages button" onClick={toEnd}>
          New messages · Jump to latest
        </button>
      )}
    </div>
  );
}
