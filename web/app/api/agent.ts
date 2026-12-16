import { HITL } from './questions';
import { ApiError } from './errors';
import { handleSessionResponse, operatorHeaders } from './operator-session';
import type { components } from './schema';
const AGENT_PATH = '/api/a2a';
const JSONRPC_VERSION = '2.0';
const MAX_EVENT_CHARACTERS = 16 * 1024 * 1024;
type ResponseEnvelope = components['schemas']['AgentResponse'];
function result<T>(envelope: ResponseEnvelope): T {
  if (envelope.error) {
    const status =
      new Map([
        [-32602, 400],
        [-32600, 400],
        [-32001, 404],
        [-32004, 409],
        [-31401, 401],
        [-31403, 403],
      ]).get(envelope.error.code) ?? 503;
    throw new ApiError(status, envelope.error.message);
  }
  if (envelope.jsonrpc !== JSONRPC_VERSION || envelope.result === undefined)
    throw new Error('Invalid agent response.');
  return envelope.result as T;
}
async function call(method: string, params: unknown, signal?: AbortSignal, contextId?: string) {
  const response = await fetch(AGENT_PATH, {
    method: 'POST',
    signal,
    headers: {
      ...operatorHeaders(),
      'Content-Type': 'application/json',
      'A2A-Version': '1.0',
      'A2A-Extensions': HITL,
      ...(contextId ? { 'X-Briquettes-Context-ID': contextId } : {}),
    },
    body: JSON.stringify({ jsonrpc: JSONRPC_VERSION, id: crypto.randomUUID(), method, params }),
  });
  if (!response.ok) {
    handleSessionResponse(response);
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
  const response = await call(method, params, signal);
  return result<T>((await response.json()) as ResponseEnvelope);
}
/** Consume standard A2A SSE payloads; callers own cancellation and canonical recovery. */
export async function* agentEvents<T>(
  method: string,
  params: unknown,
  signal: AbortSignal,
  contextId?: string,
): AsyncGenerator<T> {
  const response = await call(method, params, signal, contextId);
  if (!response.headers.get('Content-Type')?.includes('text/event-stream')) {
    result((await response.json()) as ResponseEnvelope);
    throw new Error('Agent did not open an event stream.');
  }
  const reader = response.body?.getReader();
  if (!reader) throw new Error('Agent returned no event stream.');
  const decoder = new TextDecoder();
  let buffer = '';
  let lines: string[] = [];
  let size = 0;
  try {
    while (true) {
      const { value, done } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      if (buffer.length > MAX_EVENT_CHARACTERS)
        throw new Error('Agent event exceeds the display limit.');
      let end: number;
      while ((end = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, end).replace(/\r$/, '');
        buffer = buffer.slice(end + 1);
        if (line === '') {
          if (lines.length) yield result<T>(JSON.parse(lines.join('\n')) as ResponseEnvelope);
          lines = [];
          size = 0;
        } else if (line.startsWith('data:')) {
          const data = line.slice(5).replace(/^ /, '');
          size += line.length + 1;
          if (size > MAX_EVENT_CHARACTERS)
            throw new Error('Agent event exceeds the display limit.');
          lines.push(data);
        }
      }
      if (done) break;
    }
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}
