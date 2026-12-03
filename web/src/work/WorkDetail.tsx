import { useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { Check, GitBranch, MessageSquare, Square } from 'lucide-react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { keys, useItem } from '../api/query';
import { Breadcrumb, Failure, Loading, Status } from '../components/ui';
import { SwimLanes } from './SwimLanes';
import { CancelWorkDialog } from './CancelWorkDialog';
export function WorkDetail() {
  const { id = '' } = useParams();
  const query = useItem(id);
  const client = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  const [acknowledged, setAcknowledged] = useState(false);
  const item = query.data;
  const requested = acknowledged || !!item?.cancellation_requested;
  useEffect(() => {
    document.title = `${item?.title || 'Work item'} · Briquettes`;
  }, [item?.title]);
  useEffect(() => {
    setAcknowledged(false);
    setConfirm(false);
  }, [id]);
  useEffect(() => {
    if (item && item.status !== 'open') {
      setAcknowledged(false);
    }
  }, [id, item?.status]);
  if (query.isPending) return <Loading label="Loading work item" />;
  if (query.isError && !item)
    return (
      <Failure onRetry={() => void query.refetch()}>This work item could not be loaded</Failure>
    );
  if (!item) return null;
  return (
    <div className="page work-detail">
      <Breadcrumb section="Work items" to="/work" title={item.repository.name} />
      <div className="work-detail-heading">
        <div>
          <div className="work-detail-state">
            <Status
              value={item.status === 'open' && requested ? 'cancellation_requested' : item.status}
            />
            <span className="repository-label">
              <GitBranch size={14} aria-hidden="true" />
              {item.repository.name}
            </span>
          </div>
          <h1>{item.title}</h1>
        </div>
        <div className="work-detail-actions">
          <Link className="button secondary" to={`/conversations/${item.foreman.session_id}`}>
            <MessageSquare size={16} aria-hidden="true" />
            Talk to foreman
          </Link>
          {item.status === 'open' && (
            <button
              className="button cancel-button"
              onClick={() => setConfirm(true)}
              disabled={requested}
            >
              <Square size={13} aria-hidden="true" />
              Cancel work
            </button>
          )}
        </div>
      </div>
      {requested && item.status === 'open' && (
        <div className="inline-warning" role="status">
          Cancellation requested. Waiting for Briquettes to confirm the item’s state.
        </div>
      )}
      {query.isError && (
        <div className="inline-warning" role="status">
          Updates are unavailable. Showing the last loaded work item.
        </div>
      )}
      <div className="work-brief">
        <div className="brief-main">
          <div className="section-label">THE BRIEF</div>
          <div className="markdown">
            <ReactMarkdown remarkPlugins={[remarkGfm]}>{item.description}</ReactMarkdown>
          </div>
        </div>
        <dl className="brief-facts">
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
            <dd>{item.sandbox ? <Status value={item.sandbox.status} /> : 'Not requested'}</dd>
          </div>
        </dl>
      </div>
      {item.sandbox?.error && (
        <p role="status" className="inline-warning">
          Sandbox: {item.sandbox.error}
        </p>
      )}
      {item.completion && (
        <section className="completion-summary">
          <h2>
            <Check size={18} aria-hidden="true" />
            Completion summary
          </h2>
          <div className="markdown">
            <ReactMarkdown remarkPlugins={[remarkGfm]}>{item.completion.summary}</ReactMarkdown>
          </div>
        </section>
      )}
      <SwimLanes item={item} />
      <CancelWorkDialog
        id={item.id}
        title={item.title}
        open={confirm}
        onOpenChange={setConfirm}
        onRequested={() => {
          setAcknowledged(true);

          void client.invalidateQueries({ queryKey: keys.item(id) });
          void client.invalidateQueries({ queryKey: keys.work });
        }}
      />
    </div>
  );
}
