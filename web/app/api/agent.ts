import { HITL } from './questions';
import { ApiError } from './errors';
import { authenticatedFetch } from './session';
import type { components } from './schema';
const AGENT_PATH = '/api/a2a';
const JSONRPC_VERSION = '2.0';
const MAX_EVENT_CHARACTERS = 16 * 1024 * 1024;
const agentErrorStatuses = new Map([
  [-32602, 400],
  [-32600, 400],
  [-32001, 404],
  [-32004, 409],
  [-31401, 401],
  [-31403, 403],
]);
type ResponseEnvelope = components['schemas']['AgentResponse'];
function result<T>(envelope: ResponseEnvelope): T {
  if (envelope.error) {
    const status = agentErrorStatuses.get(envelope.error.code) ?? 503;
    throw new ApiError(status, envelope.error.message);
  }
  if (envelope.jsonrpc !== JSONRPC_VERSION || envelope.result === undefined) {
    throw new Error('Invalid agent response.');
  }
  return envelope.result as T;
}
async function call(
  method: string,
  params: unknown,
  { signal, contextId }: { signal?: AbortSignal; contextId?: string },
) {
  const response = await authenticatedFetch(AGENT_PATH, {
    method: 'POST',
    signal,
    headers: {
      'Content-Type': 'application/json',
      'A2A-Version': '1.0',
      'A2A-Extensions': HITL,
      ...(contextId ? { 'X-Briquettes-Context-ID': contextId } : {}),
    },
    body: JSON.stringify({ jsonrpc: JSONRPC_VERSION, id: crypto.randomUUID(), method, params }),
  });
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      error?.message ?? 'Briquettes could not complete this request.',
    );
  }
  return response;
}
/** Call the standard A2A JSON-RPC binding, retaining explicit error semantics. */
export async function agentCall<T>(
  method: string,
  params: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await call(method, params, { signal });
  return result<T>((await response.json()) as ResponseEnvelope);
}

async function eventReader(response: Response) {
  if (!response.headers.get('Content-Type')?.includes('text/event-stream')) {
    result((await response.json()) as ResponseEnvelope);
    throw new Error('Agent did not open an event stream.');
  }
  const reader = response.body?.getReader();
  if (!reader) {
    throw new Error('Agent returned no event stream.');
  }
  return reader;
}

class EventStream {
  private readonly decoder = new TextDecoder();
  private buffer = '';
  private lines: string[] = [];
  private size = 0;

  *decode(value: Uint8Array | undefined, done: boolean): Generator<string> {
    this.buffer += this.decoder.decode(value, { stream: !done });
    checkEventSize(this.buffer.length);
    let end: number;
    while ((end = this.buffer.indexOf('\n')) >= 0) {
      const line = this.buffer.slice(0, end).replace(/\r$/, '');
      this.buffer = this.buffer.slice(end + 1);
      if (line) {
        this.collectData(line);
        continue;
      }
      const complete = this.lines;
      this.lines = [];
      this.size = 0;
      if (complete.length) {
        yield complete.join('\n');
      }
    }
  }

  private collectData(line: string) {
    if (line.startsWith('data:')) {
      this.size += line.length + 1;
      checkEventSize(this.size);
      this.lines.push(line.slice(5).replace(/^ /, ''));
    }
  }
}

function checkEventSize(size: number) {
  if (size > MAX_EVENT_CHARACTERS) {
    throw new Error('Agent event exceeds the display limit.');
  }
}

async function* readEvents<T>(reader: ReadableStreamDefaultReader<Uint8Array>): AsyncGenerator<T> {
  const events = new EventStream();
  try {
    while (true) {
      const { value, done } = await reader.read();
      for (const payload of events.decode(value, done)) {
        yield result<T>(JSON.parse(payload) as ResponseEnvelope);
      }
      if (done) {
        break;
      }
    }
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

/** Consume standard A2A SSE payloads; callers own cancellation and canonical recovery. */
export async function* agentEvents<T>(
  method: string,
  params: unknown,
  signal: AbortSignal,
  contextId?: string,
): AsyncGenerator<T> {
  const response = await call(method, params, { signal, contextId });
  yield* readEvents<T>(await eventReader(response));
}
