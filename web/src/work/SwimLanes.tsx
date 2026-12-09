import { Link } from 'react-router-dom';
import { Braces, Diamond, MessageSquare, Orbit, ScanEye, Server } from 'lucide-react';
import { withWorkScope, type WorkItem } from '../api/client';
import { loadedMessages, useConversation } from '../api/query';
import { relativeTime, roleNames, roles, Status } from '../components/ui';
const icons = { foreman: Orbit, spec: Diamond, implement: Braces, review: ScanEye, platform: Server };
function Lane({
  role,
  id,
  requests = [],
  workItemID,
}: {
  role: (typeof roles)[number];
  id?: string;
  workItemID: string;
  requests?: WorkItem['experts'][string]['requests'];
}) {
  const query = useConversation(id ?? '', workItemID);
  const messages = loadedMessages(query.data?.pages);
  const Icon = icons[role];
  return (
    <div className={`swim-lane lane-${role}`}>
      <div className="lane-label">
        <span className={`team-avatar avatar-${role}`}>
          <Icon size={19} aria-hidden="true" />
        </span>
        <div>
          <h3>{roleNames[role]}</h3>
          <span>
            {id
              ? messages.length
                ? `${messages.length} loaded ${messages.length === 1 ? 'turn' : 'turns'}`
                : 'Connected'
              : requests.length
                ? `${requests.length} recorded ${requests.length === 1 ? 'request' : 'requests'}`
                : 'Not assigned'}
          </span>
        </div>
      </div>
      <div className="lane-track">
        {requests.length && (!id || (query.isSuccess && !messages.length)) ? (
          requests.map((request) => (
            <div className="request-card recorded-request" key={request.request_id}>
              <span className="status">Request recorded</span>
              <code>{request.request_id}</code>
              <p>{id ? 'No agent message visible yet' : 'No conversation recorded yet'}</p>
            </div>
          ))
        ) : !id ? (
          <div className="lane-empty">
            <span className="lane-empty-line" />
            No conversation yet
          </div>
        ) : query.isError ? (
          <div className="lane-empty">
            <span>Status unavailable</span>
            <button className="text-button" onClick={() => void query.refetch()}>
              Retry
            </button>
          </div>
        ) : query.isPending ? (
          <div className="lane-empty">Loading activity…</div>
        ) : messages.length ? (
          [...messages].reverse().map((message) => {
            const prompt = message.entries.find((e) => e.role === 'user')?.text;
            const response = [...message.entries]
              .reverse()
              .find((e) => e.role === 'agent' && e.kind !== 'tool')?.text;
            return (
              <Link
                key={message.id}
                className="request-card"
                to={`${withWorkScope(`/conversations/${id}`, workItemID)}#message-${message.id}`}
              >
                <div className="request-card-heading">
                  <Status value={message.status} />
                  <MessageSquare size={14} aria-hidden="true" />
                </div>
                <strong>{prompt?.slice(0, 130) || 'Agent request'}</strong>
                {response && <p>{response.slice(0, 160)}</p>}
                {message.created_at && (
                  <time className="request-card-time" dateTime={message.created_at}>
                    {relativeTime(message.created_at)}
                  </time>
                )}
                <span className="request-card-link">Inspect conversation</span>
              </Link>
            );
          })
        ) : (
          <div className="lane-empty">
            No requests yet<Link to={`/conversations/${id}`}>Open conversation</Link>
          </div>
        )}
        {query.hasNextPage && (
          <button
            className="button secondary"
            disabled={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            Load more turns
          </button>
        )}
      </div>
    </div>
  );
}
export function SwimLanes({ item }: { item: WorkItem }) {
  return (
    <section className="swim-lanes" aria-label="Agent swim lanes">
      <div className="swim-heading">
        <div>
          <span className="eyebrow">AGENT ACTIVITY</span>
          <h2>The work, across your team</h2>
        </div>
        <span className="quiet-label">Parallel lanes · Actual request states</span>
      </div>
      <div className="lanes-board">
        {roles.map((role) => (
          <Lane
            key={role}
            workItemID={item.id}
            requests={role === 'foreman' ? [] : (item.experts[role]?.requests ?? [])}
            role={role}
            id={
              role === 'foreman'
                ? item.foreman.session_id
                : item.experts[role]?.session_id || undefined
            }
          />
        ))}
      </div>
      <p className="lane-footnote">
        Agents can work in parallel and return to earlier requests. Lanes show conversations, not a
        prescribed stage order.
      </p>
    </section>
  );
}
