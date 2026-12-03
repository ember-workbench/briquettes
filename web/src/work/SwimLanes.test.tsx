import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { expect, it, vi } from 'vitest';
import { SwimLanes } from './SwimLanes';
import type { WorkItem } from '../api/client';
it('shows a retained request before its expert conversation exists', () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(
      async () =>
        new Response(JSON.stringify({ id: 'owner', name: 'Work', role: 'foreman', messages: [] })),
    ),
  );
  const item: WorkItem = {
    id: 'work',
    title: 'Work',
    description: 'Details',
    status: 'open',
    repository: { name: 'repo', url: 'https://example.com/repo', base_branch: 'main' },
    caller: { actor_name: 'owner', actor_id: 'owner' },
    foreman: { actor_id: 'owner', session_id: 'owner' },
    experts: {
      review: {
        session_id: '',
        requests: [
          { request_id: 'review-request-1', caller: { actor_id: 'owner', actor_name: 'owner' } },
        ],
      },
    },
  };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <SwimLanes item={item} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(screen.getByText('review-request-1')).toBeInTheDocument();
  expect(screen.getByText('No conversation recorded yet')).toBeInTheDocument();
});
