import { useEffect, useRef, useState } from 'react';
import { CornerDownLeft, LoaderCircle, Send } from 'lucide-react';
const DRAFT_PREFIX = 'briquettes:draft:';
function readDraft(id: string) {
  try {
    return localStorage.getItem(DRAFT_PREFIX + id) ?? '';
  } catch {
    return '';
  }
}
/** Preserve destination conflicts and clear only the source copy being transferred. */
export function transferDraft(sourceId: string, destinationId: string, text: string) {
  try {
    const destination = localStorage.getItem(DRAFT_PREFIX + destinationId);
    if (destination && destination !== text) return destination;
    localStorage.setItem(DRAFT_PREFIX + destinationId, text);
    if (localStorage.getItem(DRAFT_PREFIX + sourceId) === text) {
      localStorage.removeItem(DRAFT_PREFIX + sourceId);
    }
  } catch {
    // Navigation can still carry the draft when browser storage is unavailable.
  }
  return text;
}
export function Composer({
  conversationId,
  onSend,
  disabled,
  autoFocus = false,
  recovery,
  initialDraft = '',
  onDraftChange,
  onRecoveryApplied,
}: {
  conversationId: string;
  onSend: (text: string) => Promise<void>;
  disabled: boolean;
  autoFocus?: boolean;
  recovery?: { requestID: string; text: string };
  initialDraft?: string;
  onDraftChange?: (text: string) => void;
  onRecoveryApplied?: () => void;
}) {
  const [text, setText] = useState(() => readDraft(conversationId) || initialDraft);
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState('');
  const input = useRef<HTMLTextAreaElement>(null);
  const lock = useRef(false);
  useEffect(() => {
    if (autoFocus) input.current?.focus({ preventScroll: true });
  }, [autoFocus]);
  const update = (value: string) => {
    setText(value);
    onDraftChange?.(value);
    try {
      localStorage.setItem(DRAFT_PREFIX + conversationId, value);
    } catch {
      /* A draft still lives in React state if browser storage is unavailable. */
    }
  };
  useEffect(() => {
    if (!recovery) return;
    if (text) {
      setNotice('A newer draft is already open. Copy the message above to keep both drafts.');
      input.current?.focus({ preventScroll: true });
      return;
    }
    update(recovery.text);
    onRecoveryApplied?.();
    setNotice('');
    input.current?.focus({ preventScroll: true });
  }, [recovery]);
  const submit = async () => {
    if (!text.trim() || lock.current || disabled) return;
    lock.current = true;
    setSending(true);
    setNotice('');
    const submitted = text;
    update('');
    try {
      await onSend(submitted);
    } finally {
      lock.current = false;
      setSending(false);
    }
  };
  return (
    <div className="composer-wrap">
      {notice && (
        <p className="composer-error" role="status">
          {notice}
        </p>
      )}
      <form
        className={`composer ${sending ? 'is-sending' : ''}`}
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <label className="sr-only" htmlFor="foreman-message">
          Message the foreman
        </label>
        <textarea
          ref={input}
          id="foreman-message"
          value={text}
          onChange={(e) => update(e.target.value)}
          placeholder="Talk to your foreman…"
          rows={3}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void submit();
            }
          }}
        />
        <div className="composer-actions">
          <span>
            <span className="composer-dot" />
            Foreman
            <span className="composer-shortcut">
              <kbd>Enter</kbd> to send · <kbd>Shift</kbd>
              <CornerDownLeft size={12} aria-hidden="true" /> for a new line
            </span>
          </span>
          <button
            type="submit"
            className="send-button"
            aria-label="Send message"
            disabled={disabled || sending || !text.trim()}
          >
            {sending ? (
              <LoaderCircle size={17} className="spin" aria-hidden="true" />
            ) : (
              <Send size={17} aria-hidden="true" />
            )}
          </button>
        </div>
      </form>
      <p className="composer-hint">The foreman coordinates your team. You stay in control.</p>
    </div>
  );
}
