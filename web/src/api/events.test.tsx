import { renderHook, waitFor, act } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import type { PropsWithChildren } from 'react';
import { useMessageEvents } from './events';
import { useConversation } from './query';
class Source extends EventTarget {
  static all: Source[] = [];
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  constructor(public url: string) {
    super();
    Source.all.push(this);
  }
  close() {
    this.closed = true;
  }
}
afterEach(() => {
  vi.unstubAllGlobals();
});
it('reconciles canonical history and re-subscribes after a dropped native stream', async () => {
  Source.all = [];
  vi.stubGlobal('EventSource', Source);
  const fetch = vi.fn(
    async () =>
      new Response(
        JSON.stringify({
          id: 'owner',
          name: 'Test',
          role: 'foreman',
          messages: [{ id: 'message-1', conversation_id: 'owner', status: 'working', entries: [] }],
        }),
        { headers: { 'Content-Type': 'application/json' } },
      ),
  );
  vi.stubGlobal('fetch', fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { unmount } = renderHook(
    () => {
      useConversation('owner');
      return useMessageEvents('owner', [
        { id: 'message-1', conversation_id: 'owner', status: 'working', entries: [] },
      ]);
    },
    { wrapper },
  );
  await waitFor(() => expect(fetch).toHaveBeenCalled());
  act(() => Source.all[0].onerror?.());
  await waitFor(() => expect(fetch.mock.calls.length).toBeGreaterThan(1));
  await waitFor(() => expect(Source.all.length).toBeGreaterThan(1), { timeout: 3500 });
  expect(Source.all[0].closed).toBe(true);
  unmount();
  expect(Source.all.every((s) => s.closed)).toBe(true);
  client.clear();
});
