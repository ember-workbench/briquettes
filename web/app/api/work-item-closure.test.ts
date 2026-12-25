import { expect, it, vi } from 'vitest';
import { createClient } from './generated/client';
import { cancelWorkItem, completeWorkItem } from './generated/sdk.gen';

it('uses the browser closure paths, optional JSON, and acknowledgment responses', async () => {
  const requests: Request[] = [];
  const client = createClient({
    baseUrl: 'https://briquettes.example',
    fetch: vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = new Request(input, init);
      requests.push(request);
      const complete = request.url.endsWith('/complete');
      return Response.json(
        { status: complete ? 'completed' : 'cancellation_requested' },
        { status: complete ? 200 : 202 },
      );
    }),
  });
  const options = { client, path: { id: 'item-1' }, headers: { 'X-Briquettes-User-ID': '42' } };
  const completed = await completeWorkItem({ ...options, body: { summary: 'Reviewed.' } });
  const canceled = await cancelWorkItem(options);
  expect(completed.data).toEqual({ status: 'completed' });
  expect(canceled.data).toEqual({ status: 'cancellation_requested' });
  expect(requests.map((request) => [request.method, new URL(request.url).pathname])).toEqual([
    ['POST', '/api/work-items/item-1/complete'],
    ['POST', '/api/work-items/item-1/cancel'],
  ]);
  expect(requests[0].headers.get('X-Briquettes-User-ID')).toBe('42');
  expect(await requests[0].json()).toEqual({ summary: 'Reviewed.' });
  expect(await requests[1].text()).toBe('');
});
