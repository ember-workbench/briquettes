import { useMutation } from '@tanstack/react-query';
import { AlertTriangle } from 'lucide-react';
import { api } from '../api/client';
import { Modal } from '../components/ui';
export function CancelWorkDialog({
  id,
  title,
  open,
  onOpenChange,
  onRequested,
}: {
  id: string;
  title: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onRequested: () => void;
}) {
  const mutation = useMutation({
    mutationFn: () => api.cancel(id),
    onSuccess: () => {
      onRequested();
      onOpenChange(false);
    },
  });
  return (
    <Modal
      open={open}
      onOpenChange={(value) => {
        if (!mutation.isPending) onOpenChange(value);
      }}
      title="Cancel this work?"
      description="Briquettes will stop queued work and request cancellation of active agent messages in every connected conversation. History remains available."
    >
      <div className="cancel-item">
        <AlertTriangle size={20} aria-hidden="true" />
        <strong>{title}</strong>
      </div>
      <p className="cancel-note">
        Cancellation is best effort if an agent is unavailable. Briquettes’s canceled status does not
        guarantee that an unreachable agent has stopped.
      </p>
      {mutation.isError && (
        <p className="error-text" role="alert">
          Could not confirm the cancellation request. Check the work item’s state before trying
          again.
        </p>
      )}
      <div className="dialog-actions">
        <button
          className="button secondary"
          onClick={() => onOpenChange(false)}
          disabled={mutation.isPending}
        >
          Keep working
        </button>
        <button
          className="button danger"
          onClick={() => mutation.mutate()}
          disabled={mutation.isPending}
        >
          {mutation.isPending ? 'Requesting…' : 'Cancel this work'}
        </button>
      </div>
    </Modal>
  );
}
