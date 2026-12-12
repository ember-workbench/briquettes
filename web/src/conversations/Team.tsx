import { WORK_ITEMS_PATH } from '../routes';
import { Link, useLocation } from 'react-router-dom';
import { Braces, ChevronRight, Diamond, Orbit, ScanEye, Server } from 'lucide-react';
import { withWorkScope, type WorkItem } from '../api/client';
import { loadedTasks, useConversation } from '../api/query';
import { roleNames, roles, Status } from '../components/ui';
import { SandboxState } from '../components/SandboxState';
const icons = {
  foreman: Orbit,
  spec: Diamond,
  implement: Braces,
  review: ScanEye,
  platform: Server,
};
function AgentLink({
  role,
  id,
  count,
  workItemID,
}: {
  role: (typeof roles)[number];
  id?: string;
  count?: number;
  workItemID?: string;
}) {
  const query = useConversation(id ?? '', workItemID);
  const location = useLocation();
  const Icon = icons[role];
  const tasks = loadedTasks(query.data?.pages);
  const active = tasks.find((t) =>
    ['working', 'submitted', 'input_required', 'auth_required'].includes(t.status),
  );
  const latest = active ?? query.data?.pages[0]?.tasks.at(-1);
  const content = (
    <>
      <span className={`team-avatar avatar-${role}`}>
        <Icon size={17} aria-hidden="true" />
      </span>
      <span className="team-member-info">
        <strong>{roleNames[role]}</strong>
        {id ? (
          <span>
            {query.isError ? (
              'Status unavailable'
            ) : latest ? (
              <Status value={latest.status} />
            ) : query.isPending ? (
              'Connecting…'
            ) : (
              'No requests yet'
            )}
          </span>
        ) : (
          <span>No conversation yet</span>
        )}
      </span>
      {id && <ChevronRight size={14} className="team-chevron" aria-hidden="true" />}
    </>
  );
  return (
    <div className="team-member">
      {id ? (
        <Link
          to={withWorkScope(`/conversations/${id}`, workItemID)}
          className={location.pathname === `/conversations/${id}` ? 'selected' : ''}
        >
          {content}
        </Link>
      ) : (
        <div className="team-unassigned">{content}</div>
      )}
      {count !== undefined && count > 0 && (
        <span className="request-count">
          {count} {count === 1 ? 'request' : 'requests'}
        </span>
      )}
    </div>
  );
}
export function Team({ item, foremanID }: { item?: WorkItem; foremanID?: string }) {
  return (
    <div className="context-content">
      <div className="panel-heading">
        <span>Connected team</span>
        <span className="panel-count">
          {1 + Object.values(item?.experts ?? {}).filter((e) => e.session_id).length}
        </span>
      </div>
      <div className="team-list">
        {roles.map((role) => (
          <AgentLink
            key={role}
            role={role}
            workItemID={item?.id}
            id={
              role === 'foreman'
                ? (item?.foreman.session_id ?? foremanID)
                : item?.experts[role]?.session_id || undefined
            }
            count={role !== 'foreman' ? item?.experts[role]?.tasks.length : undefined}
          />
        ))}
      </div>
      {item ? (
        <>
          <div className="context-divider" />
          <div className="panel-heading">Work item</div>
          <Link className="context-work-link" to={`${WORK_ITEMS_PATH}/${item.id}`}>
            <Status
              value={
                item.status === 'open' && item.cancellation_requested
                  ? 'cancellation_requested'
                  : item.status
              }
            />
            <strong>{item.title}</strong>
            <span>
              Open work & swim lanes
              <ChevronRight size={14} aria-hidden="true" />
            </span>
          </Link>
          <div className="context-divider" />
          <div className="panel-heading">Workspace</div>
          <dl className="context-facts">
            <div>
              <dt>Repository</dt>
              <dd>{item.repository.name}</dd>
            </div>
            <div>
              <dt>Base branch</dt>
              <dd>
                <code>{item.repository.base_branch}</code>
              </dd>
            </div>
            <div>
              <dt>Sandbox</dt>
              <dd>
                <SandboxState item={item} />
              </dd>
            </div>
          </dl>
        </>
      ) : (
        <p className="context-note">
          The foreman creates a work item when there’s work to coordinate. Connected experts appear
          here as they join.
        </p>
      )}
    </div>
  );
}
