import { useEffect, useRef, useState } from 'react';
import { CornerDownLeft, LoaderCircle, Send } from 'lucide-react';
const DRAFT_PREFIX = 'briquettes:draft:';
const DELIVERY_ERROR =
  'Delivery could not be confirmed. Check the conversation before sending again. Your draft is saved.';
function readDraft(id: string) {
  try {
    return localStorage.getItem(DRAFT_PREFIX + id) ?? '';
  } catch {
    return '';
  }
}
export function Composer({
  conversationId,
  onSend,
  disabled,
  autoFocus = false,
  initialDraft = '',
  deliveryUnconfirmed = false,
}: {
  conversationId: string;
  onSend: (text: string) => Promise<void>;
  disabled: boolean;
  autoFocus?: boolean;
  initialDraft?: string;
  deliveryUnconfirmed?: boolean;
}) {
  const [text, setText] = useState(() => readDraft(conversationId) || initialDraft);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState(deliveryUnconfirmed ? DELIVERY_ERROR : '');
  const input = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    setText(readDraft(conversationId) || initialDraft);
    setError(deliveryUnconfirmed ? DELIVERY_ERROR : '');
    if (autoFocus) input.current?.focus({ preventScroll: true });
    if (initialDraft) {
      try {
        localStorage.setItem(DRAFT_PREFIX + conversationId, initialDraft);
      } catch {
        /* The navigation state retains the draft when storage is blocked. */
      }
    }
  }, [conversationId, initialDraft, deliveryUnconfirmed, autoFocus]);
  const update = (value: string) => {
    setText(value);
    try {
      localStorage.setItem(DRAFT_PREFIX + conversationId, value);
    } catch {
      /* A draft still lives in React state if browser storage is unavailable. */
    }
  };
  const submit = async () => {
    if (!text.trim() || sending || disabled) return;
    setSending(true);
    setError('');
    try {
      await onSend(text);
      update('');
      input.current?.focus({ preventScroll: true });
    } catch {
      setError(DELIVERY_ERROR);
    } finally {
      setSending(false);
    }
  };
  return (
    <div className="composer-wrap">
      {error && (
        <div className="composer-error" role="alert">
          {error}
        </div>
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
          readOnly={sending}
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
            {sending ? <LoaderCircle size={17} className="spin" /> : <Send size={17} />}
          </button>
        </div>
      </form>
      <p className="composer-hint">The foreman coordinates your team. You stay in control.</p>
    </div>
  );
}
