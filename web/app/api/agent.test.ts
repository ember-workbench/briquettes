import { afterEach, expect, it, vi } from 'vitest';
import { agentCall, agentEvents } from './agent';
afterEach(() => vi.unstubAllGlobals());
it('sends standard POST headers and maps definite protocol rejections', async () => {
  const request = vi.fn(
    async () =>
      new Response(
        JSON.stringify({ jsonrpc: '2.0', error: { code: -32004, message: 'Rejected' } }),
        { headers: { 'Content-Type': 'application/json' } },
      ),
  );
  vi.stubGlobal('fetch', request);
  await expect(agentCall('SendMessage', { message: { messageId: 'same' } })).rejects.toMatchObject({
    status: 409,
  });
  const [, options] = request.mock.calls[0] as unknown as [string, RequestInit];
  expect(options.method).toBe('POST');
  expect(options.headers).toMatchObject({ 'A2A-Version': '1.0' });
  expect(JSON.parse(options.body as string)).toMatchObject({
    jsonrpc: '2.0',
    method: 'SendMessage',
  });
});
it('decodes split UTF-8 CRLF multiline SSE and releases the reader', async () => {
  const bytes = new TextEncoder().encode(
    'data: {"jsonrpc":"2.0",\r\ndata: "result":{"text":"🌒"}}\r\n\r\n',
  );
  let canceled = false;
  const body = new ReadableStream({
    start(controller) {
      for (const byte of bytes) {
        controller.enqueue(Uint8Array.of(byte));
      }
    },
    cancel() {
      canceled = true;
    },
  });
  vi.stubGlobal(
    'fetch',
    async () => new Response(body, { headers: { 'Content-Type': 'text/event-stream' } }),
  );
  const events = agentEvents<{ text: string }>(
    'SubscribeToTask',
    { id: 'task' },
    new AbortController().signal,
    'context',
  );
  expect((await events.next()).value).toEqual({ text: '🌒' });
  await events.return(undefined);
  expect(canceled).toBe(true);
});
it('rejects a non-stream response without inventing task progress', async () => {
  vi.stubGlobal(
    'fetch',
    async () =>
      new Response('{"jsonrpc":"2.0","result":{}}', {
        headers: { 'Content-Type': 'application/json' },
      }),
  );
  await expect(
    agentEvents('SubscribeToTask', {}, new AbortController().signal).next(),
  ).rejects.toThrow('did not open an event stream');
});
