import { useRef, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { AlertCircle, Check, Circle, LoaderCircle, Pause, Square, X } from 'lucide-react';
import * as Dialog from '@radix-ui/react-dialog';
export const roles = ['foreman', 'spec', 'implement', 'review', 'platform'] as const;
export const roleNames: Record<string, string> = {
  foreman: 'Foreman',
  spec: 'Specification',
  implement: 'Implementation',
  review: 'Review',
  platform: 'Platform',
};
const labels: Record<string, string> = {
  open: 'Open',
  cancellation_requested: 'Cancellation requested',
  working: 'Working',
  submitted: 'Queued',
  sending: 'Sending…',
  'not-sent': 'Not sent',
  unconfirmed: 'Delivery unconfirmed',
  input_required: 'Needs your input',
  auth_required: 'Authentication required',
  completed: 'Completed',
  canceled: 'Canceled',
  failed: 'Failed',
  rejected: 'Rejected',
  unspecified: 'Unknown',
  preparing: 'Preparing',
  prepared: 'Prepared',
  deleting: 'Deleting',
  deleted: 'Deleted',
  error: 'Error',
};
export function Status({ value }: { value: string }) {
  const Icon =
    value === 'completed' || value === 'prepared'
      ? Check
      : value === 'working' || value === 'preparing' || value === 'deleting' || value === 'sending'
        ? LoaderCircle
        : value === 'input_required' || value === 'auth_required'
          ? Pause
          : value === 'failed' ||
              value === 'rejected' ||
              value === 'error' ||
              value === 'not-sent' ||
              value === 'unconfirmed'
            ? AlertCircle
            : value === 'canceled' || value === 'deleted'
              ? Square
              : Circle;
  return (
    <span className={`status status-${value}`}>
      <Icon size={13} aria-hidden="true" />
      {labels[value] ?? value}
    </span>
  );
}
export function Loading({ label = 'Loading workspace' }: { label?: string }) {
  return (
    <div className="loading" role="status">
      <LoaderCircle size={22} className="spin" aria-hidden="true" />
      <span>{label}…</span>
    </div>
  );
}
export function Failure({ onRetry, children }: { onRetry: () => void; children?: ReactNode }) {
  return (
    <div className="failure" role="alert">
      <AlertCircle size={20} aria-hidden="true" />
      <div>
        <strong>{children ?? 'Briquettes is unavailable'}</strong>
        <p>Your work is retained. Try connecting again.</p>
        <button className="button secondary" onClick={onRetry}>
          Try again
        </button>
      </div>
    </div>
  );
}
export function Empty({
  icon,
  title,
  children,
  action,
}: {
  icon: ReactNode;
  title: string;
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="empty">
      <div className="empty-icon" aria-hidden="true">
        {icon}
      </div>
      <h2>{title}</h2>
      <p>{children}</p>
      {action}
    </div>
  );
}
export function Modal({
  open,
  onOpenChange,
  title,
  description,
  children,
}: {
  open: boolean;
  onOpenChange: (value: boolean) => void;
  title: string;
  description: string;
  children: ReactNode;
}) {
  const opener = useRef<HTMLElement | null>(null);
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="dialog-overlay" />
        <Dialog.Content
          className="dialog-content"
          onOpenAutoFocus={() => {
            opener.current = document.activeElement as HTMLElement;
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            const target = opener.current?.isConnected
              ? opener.current
              : document.getElementById('main-content');
            target?.focus();
          }}
        >
          <div className="dialog-heading">
            <Dialog.Title>{title}</Dialog.Title>
            <Dialog.Close className="icon-button" aria-label="Close dialog">
              <X size={19} />
            </Dialog.Close>
          </div>
          <Dialog.Description>{description}</Dialog.Description>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
export function Breadcrumb({ section, to, title }: { section: string; to: string; title: string }) {
  return (
    <div className="breadcrumb">
      <Link to={to}>{section}</Link>
      <span aria-hidden="true">/</span>
      <span>{title}</span>
    </div>
  );
}
export function relativeTime(value?: string) {
  if (!value) return '';
  const stamp = new Date(value);
  if (Number.isNaN(stamp.valueOf())) return '';
  return new Intl.DateTimeFormat(undefined, {
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  }).format(stamp);
}
