import { renderHook, waitFor, act } from '@testing-library/react';
import { QueryClient, QueryClientProvider, type InfiniteData } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import type { PropsWithChildren } from 'react';
import { useTaskEvents } from './events';
import { useConversation } from './query';
import type { ConversationDetail } from './client';
import type { Task } from './tasks';
afterEach(() => vi.unstubAllGlobals());
it('consumes task payloads and reconciles canonical history before re-subscribing after a dropped stream', async () => {
  const streams: {
    controller: ReadableStreamDefaultController<Uint8Array>;
    signal: AbortSignal;
  }[] = [];
  let reads = 0;
  const native: Task = {
    id: 'task-1',
    contextId: 'owner',
    status: { state: 'TASK_STATE_WORKING' },
    history: [],
  };
  const fetch = vi.fn(async (_path: string, init?: RequestInit) => {
    if (init?.method === 'POST') {
      expect(JSON.parse(init.body as string)).toMatchObject({
        method: 'SubscribeToTask',
        params: { id: 'task-1' },
      });
      return new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            streams.push({ controller, signal: init.signal as AbortSignal });
          },
        }),
        { headers: { 'Content-Type': 'text/event-stream' } },
      );
    }
    reads++;
    return new Response(
      JSON.stringify({
        id: 'owner',
        name: 'Test',
        role: 'foreman',
        tasks: [{ id: 'task-1', context_id: 'owner', status: 'working', entries: [] }],
      }),
    );
  });
  vi.stubGlobal('fetch', fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { unmount } = renderHook(
    () => {
      useConversation('owner');
      return useTaskEvents('owner', [
        { id: 'task-1', context_id: 'owner', status: 'working', entries: [] },
      ]);
    },
    { wrapper },
  );
  await waitFor(() => expect(streams).toHaveLength(1));
  const emit = (value: unknown) =>
    streams
      .at(-1)!
      .controller.enqueue(
        new TextEncoder().encode(
          `data: ${JSON.stringify({ jsonrpc: '2.0', id: 'observe', result: value })}\n\n`,
        ),
      );
  act(() => {
    emit({ task: native });
    emit({
      artifactUpdate: {
        taskId: 'task-1',
        contextId: 'owner',
        artifact: { artifactId: 'answer', parts: [{ text: 'Hello' }] },
      },
    });
    emit({
      artifactUpdate: {
        taskId: 'task-1',
        contextId: 'owner',
        append: true,
        artifact: { artifactId: 'answer', parts: [{ text: ' world' }] },
      },
    });
  });
  await waitFor(() =>
    expect(
      client.getQueryData<InfiniteData<ConversationDetail>>(['conversation', 'owner'])?.pages[0]
        .tasks[0].entries[0]?.text,
    ).toBe('Hello world'),
  );
  act(() =>
    emit({
      artifactUpdate: {
        taskId: 'task-1',
        contextId: 'owner',
        artifact: { artifactId: 'answer', parts: [{ text: 'Replacement' }] },
      },
    }),
  );
  await waitFor(() =>
    expect(
      client.getQueryData<InfiniteData<ConversationDetail>>(['conversation', 'owner'])?.pages[0]
        .tasks[0].entries[0]?.text,
    ).toBe('Replacement'),
  );
  const before = reads;
  act(() => streams[0].controller.error(new Error('connection lost')));
  await waitFor(() => expect(reads).toBeGreaterThan(before));
  await waitFor(() => expect(streams).toHaveLength(2), { timeout: 3500 });
  act(() => emit({ task: native }));
  act(() =>
    emit({
      statusUpdate: {
        taskId: 'task-1',
        contextId: 'owner',
        status: { state: 'TASK_STATE_COMPLETED' },
      },
    }),
  );
  await waitFor(() =>
    expect(
      client.getQueryData<InfiniteData<ConversationDetail>>(['conversation', 'owner'])?.pages[0]
        .tasks[0].status,
    ).toBe('completed'),
  );
  unmount();
  expect(streams[1].signal.aborted).toBe(true);
  client.clear();
});
