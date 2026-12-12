import { WORK_ITEMS_PATH } from '../routes';
import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ChevronRight, GitBranch, Layers3, Plus, Search } from 'lucide-react';
import { useWork } from '../api/query';
import { Empty, Failure, Loading, Status } from '../components/ui';
import { useWorkspace } from '../components/Shell';
export function WorkPage() {
  const query = useWork();
  const [filter, setFilter] = useState('open');
  const [search, setSearch] = useState('');
  const { newConversation } = useWorkspace();
  const all = query.data?.items ?? [];
  const items = all.filter(
    (i) =>
      (filter === 'all' || i.status === filter) &&
      (i.title + ' ' + i.repository.name).toLowerCase().includes(search.toLowerCase()),
  );
  useEffect(() => {
    document.title = 'Work items · Briquettes';
  }, []);
  return (
    <div className="page work-page">
      <div className="page-topline">
        <span className="eyebrow">THE FACTORY FLOOR</span>
        <span className="quiet-label">Work coordinated by your agents</span>
      </div>
      <div className="page-heading">
        <div>
          <h1>
            Work in motion<span className="heading-period">.</span>
          </h1>
          <p>Every work item. Every handoff. One place to follow it.</p>
        </div>
        <button className="button primary" onClick={newConversation}>
          <Plus size={17} aria-hidden="true" />
          Start with the foreman
        </button>
      </div>
      <div className="work-toolbar">
        <div className="status-filters" role="group" aria-label="Filter work by status">
          {['open', 'completed', 'canceled', 'all'].map((status) => (
            <button key={status} aria-pressed={filter === status} onClick={() => setFilter(status)}>
              {status === 'all' ? 'All work' : status[0].toUpperCase() + status.slice(1)}
              <span>{all.filter((i) => status === 'all' || i.status === status).length}</span>
            </button>
          ))}
        </div>
        <label className="search-field">
          <Search size={16} aria-hidden="true" />
          <input
            aria-label="Search work items"
            placeholder="Search work…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </label>
      </div>
      {query.isPending ? (
        <Loading label="Loading work items" />
      ) : query.isError ? (
        <Failure onRetry={() => void query.refetch()} />
      ) : items.length ? (
        <div className="work-list">
          {items.map((item) => (
            <Link className="work-card" to={`${WORK_ITEMS_PATH}/${item.id}`} key={item.id}>
              <div className="work-card-top">
                <span className="repository-label">
                  <GitBranch size={14} aria-hidden="true" />
                  {item.repository.name}
                </span>
                <Status
                  value={
                    item.status === 'open' && item.cancellation_requested
                      ? 'cancellation_requested'
                      : item.status
                  }
                />
              </div>
              <h2>{item.title}</h2>
              <p>{item.description}</p>
              <div className="work-card-bottom">
                <div
                  className="mini-team"
                  aria-label={`${1 + Object.values(item.experts).filter((e) => e.session_id).length} connected agents`}
                >
                  <span className="avatar-foreman">F</span>
                  {Object.entries(item.experts)
                    .filter(([, e]) => e.session_id)
                    .map(([role]) => (
                      <span className={`avatar-${role}`} key={role}>
                        {role[0].toUpperCase()}
                      </span>
                    ))}
                </div>
                <span>
                  Follow the work
                  <ChevronRight size={15} aria-hidden="true" />
                </span>
              </div>
            </Link>
          ))}
        </div>
      ) : (
        <Empty
          icon={<Layers3 size={32} />}
          title={
            search
              ? 'No matching work'
              : filter === 'open'
                ? 'A clear factory floor'
                : 'No work items here'
          }
          action={
            !all.length && (
              <button className="button primary" onClick={newConversation}>
                Start a conversation
              </button>
            )
          }
        >
          {search
            ? 'Try another title or repository.'
            : !all.length
              ? 'Tell the foreman what you need. Work items appear here when it starts coordinating your team.'
              : 'Work matching this status will appear here.'}
        </Empty>
      )}
    </div>
  );
}
