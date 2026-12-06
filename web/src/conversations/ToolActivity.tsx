import { Terminal } from 'lucide-react';
import type { ConversationEntry } from '../api/client';
import { CopyText } from './CopyText';

// Bound expansion of nested provider data; deeper values remain inspectable as JSON.
const maxExpansionDepth = 12;

function parseContainer(text: string): unknown {
  const trimmed = text.trim();
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return text;
  try {
    return JSON.parse(trimmed);
  } catch {
    return text;
  }
}

function ToolValue({
  value,
  depth = 0,
  decodeJSON = false,
}: {
  value: unknown;
  depth?: number;
  decodeJSON?: boolean;
}) {
  const candidate =
    typeof value === 'string' && depth < maxExpansionDepth ? parseContainer(value) : value;
  // Shell receipts can be JSON inside MCP text; source files and ordinary stdout
  // must retain their exact whitespace even when they happen to contain JSON.
  const commandReceipt =
    candidate !== null &&
    typeof candidate === 'object' &&
    'handle' in candidate &&
    'status' in candidate &&
    'output' in candidate;
  const decoded = decodeJSON || commandReceipt ? candidate : value;
  if (decoded !== null && typeof decoded === 'object' && depth < maxExpansionDepth) {
    const fields = Object.entries(decoded);
    if (fields.length === 1 && (fields[0][0] === 'result' || fields[0][0] === 'response')) {
      return <ToolValue value={fields[0][1]} depth={depth + 1} decodeJSON />;
    }
    if (
      'type' in decoded &&
      decoded.type === 'text' &&
      'text' in decoded &&
      typeof decoded.text === 'string' &&
      fields.length === 2
    ) {
      return <ToolValue value={decoded.text} depth={depth + 1} />;
    }
    if (fields.length > 0) {
      return (
        <dl className="tool-fields">
          {fields.map(([key, child]) => (
            <div className="tool-field" key={key}>
              <dt>{Array.isArray(decoded) ? `Item ${Number(key) + 1}` : key}</dt>
              <dd>
                <ToolValue
                  value={child}
                  depth={depth + 1}
                  decodeJSON={key === 'result' || key === 'response'}
                />
              </dd>
            </div>
          ))}
        </dl>
      );
    }
  }
  const text = typeof decoded === 'string' ? decoded : JSON.stringify(decoded, null, 2);
  return (
    <div className="tool-value">
      <CopyText text={text ?? ''} />
      <pre>{text}</pre>
    </div>
  );
}

function ToolContent({ text }: { text: string }) {
  const payload = parseContainer(text);
  return (
    <div className="tool-content">
      {payload !== null &&
      typeof payload === 'object' &&
      !Array.isArray(payload) &&
      Object.keys(payload).length > 0 ? (
        Object.entries(payload)
          .filter(
            ([key]) =>
              !('args' in payload || 'response' in payload) || (key !== 'id' && key !== 'name'),
          )
          .map(([key, value]) => (
            <section
              key={key}
              aria-label={key === 'args' ? 'Arguments' : key === 'response' ? 'Result' : key}
            >
              <h4>{key === 'args' ? 'Arguments' : key === 'response' ? 'Result' : key}</h4>
              <ToolValue value={value} decodeJSON={key === 'response'} />
            </section>
          ))
      ) : (
        <ToolValue value={payload} />
      )}
      <details className="tool-raw">
        <summary>Raw payload</summary>
        <CopyText text={text} />
        <pre aria-label="Raw tool payload">{text}</pre>
      </details>
    </div>
  );
}

export function ToolActivity({
  entry,
  open,
  onOpenChange,
}: {
  entry: ConversationEntry;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <details
      className="tool-entry"
      open={open}
      onToggle={(event) => {
        if (event.currentTarget.open !== open) onOpenChange(event.currentTarget.open);
      }}
    >
      <summary>
        <Terminal size={15} aria-hidden="true" />
        Tool Activity{entry.tool_name ? ` - ${entry.tool_name}` : ''}
        <span>Inspect</span>
      </summary>
      {open && <ToolContent text={entry.text} />}
    </details>
  );
}
