import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Check, Copy, Terminal, UserRound } from 'lucide-react';
import type { ConversationEntry, ConversationMessage } from '../api/client';
import { relativeTime, roleNames, Status } from '../components/ui';

function CopyText({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  return (
    <button
      className="icon-button copy-button"
      aria-label={copied ? 'Copied' : 'Copy message'}
      onClick={() => {
        void navigator.clipboard
          ?.writeText(text)
          .then(() => {
            setCopied(true);
            timer.current = setTimeout(() => setCopied(false), 1800);
          })
          .catch(() => {});
      }}
    >
      {copied ? <Check size={14} /> : <Copy size={14} />}
    </button>
  );
}
function Entry({ entry, role }: { entry: ConversationEntry; role: string }) {
  const user = entry.role === 'user';
  const sender = user ? (role === 'foreman' ? 'You' : 'Foreman') : (roleNames[role] ?? role);
  if (entry.kind === 'tool')
    return (
      <details className="tool-entry">
        <summary>
          <Terminal size={15} aria-hidden="true" />
          Tool Activity{entry.tool_name ? ` - ${entry.tool_name}` : ''}
          <span>Inspect</span>
        </summary>
        <pre>{entry.text}</pre>
      </details>
    );
  return (
    <article
      className={`transcript-entry ${user ? 'entry-user' : 'entry-agent'}`}
      aria-label={`${sender} message`}
    >
      <div
        className={`message-avatar ${user ? 'avatar-user' : `avatar-${role}`}`}
        aria-hidden="true"
      >
        {user ? (
          <UserRound size={15} />
        ) : role === 'foreman' ? (
          'F'
        ) : role === 'spec' ? (
          'S'
        ) : role === 'implement' ? (
          'I'
        ) : (
          'R'
        )}
      </div>
      <div className="message-content">
        <div className="message-byline">
          <strong>{sender}</strong>
          {!user && <span className="agent-label">AGENT</span>}
          {entry.created_at && (
            <time dateTime={entry.created_at}>{relativeTime(entry.created_at)}</time>
          )}
          <CopyText text={entry.text} />
        </div>
        <div className="markdown">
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
      </div>
    </article>
  );
}
export function Transcript({
  messages,
  role,
  focusTask = '',
}: {
  messages: ConversationMessage[];
  role: string;
  focusTask?: string;
}) {
  const region = useRef<HTMLDivElement>(null);
  const nearEnd = useRef(true);
  const initial = useRef(true);
  const focused = useRef('');
  const [unread, setUnread] = useState(false);
  const fingerprint = messages
    .map((t) => `${t.id}:${t.status}:${t.entries.map((e) => `${e.id}:${e.text}`).join(',')}`)
    .join('|');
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
            {message.entries.map((entry) => (
              <Entry key={entry.id} entry={entry} role={role} />
            ))}
            <div className="turn-state">
              <span className="turn-line" />
              <Status value={message.status} />
            </div>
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
