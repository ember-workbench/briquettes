import { CircleQuestionMark } from 'lucide-react';
import type { WorkItem } from '../api/client';
import { Status } from './ui';

/** Show the current sandbox lifecycle and its public error, if any. */
export function SandboxState({ item }: { item: WorkItem }) {
  const sandbox = item.sandbox;
  return (
    <>
      {sandbox ? (
        sandbox.status ? (
          <Status value={sandbox.status} />
        ) : (
          <span className="status">
            <CircleQuestionMark size={13} aria-hidden="true" />
            Unknown
          </span>
        )
      ) : (
        'Not requested'
      )}
      {sandbox?.error && (
        <p role="status" className="error-text">
          Sandbox: {sandbox.error}
        </p>
      )}
    </>
  );
}
