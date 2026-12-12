import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import axe from 'axe-core';
import { App } from './app';
import { nativeTask, idleTaskStream } from './api/test-agent';
import type { ConversationDetail, WorkItem } from './api/client';

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});

const item: WorkItem = {
  id: 'work-1',
  title: 'Fix worker recovery',
  description: 'Recover interrupted work without duplicating messages.',
  repository: {
    name: 'briquettes',
    url: 'https://github.com/example/briquettes.git',
    base_branch: 'main',
  },
  status: 'open',
  cancellation_requested: false,
  caller: { actor_name: 'foreman', actor_id: 'owner' },
  foreman: { actor_id: 'owner', session_id: 'owner-1' },
  experts: {
    spec: {
      session_id: 'expert-1',
      tasks: [{ task_id: 'request-1', caller: { actor_name: 'foreman', actor_id: 'owner' } }],
    },
  },
  sandbox: { status: 'prepared' },
};
const detail = (id: string) => ({
  id,
  name: 'Worker recovery',
  role: id === 'owner-1' ? 'foreman' : 'spec',
  work_item_id: 'work-1',
  tasks: [
    {
      id: 'message-1',
      context_id: id,
      status: 'input_required',
      entries: [
        { id: 'message-1', role: 'user', kind: 'message', text: 'Investigate worker recovery' },
        {
          id: 'answer-1',
          role: 'agent',
          kind: 'message',
          text: 'Should recovery retry the interrupted request?',
        },
      ],
    },
  ],
});
function CurrentRoute() {
  const location = useLocation();
  return <output aria-label="Current route">{location.pathname + location.hash}</output>;
}
function setup(path: string, questions = false, failure?: 'send' | 'create') {
  let rejected = false;
  item.cancellation_requested = false;
  item.status = 'open';
  item.sandbox = { status: 'prepared' };
  const current = detail('owner-1') as ConversationDetail;
  if (questions)
    current.tasks[0].question = {
      id: 'question-1',
      questions: [{ text: 'Delivery?', choices: ['Pull request', 'Branch'], multiple: false }],
    };
  vi.stubGlobal(
    'EventSource',
    class extends EventTarget {
      onopen = null;
      onerror = null;
      close() {}
    },
  );
  const calls: { path: string; body?: string }[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init?: RequestInit) => {
      const path = String(input);
      if (path === '/api/a2a' && JSON.parse(init!.body as string).method === 'SubscribeToTask')
        return idleTaskStream(init?.signal);
      calls.push({ path, body: init?.body as string | undefined });
      if (
        !rejected &&
        ((failure === 'create' && path === '/api/conversations' && init?.method === 'POST') ||
          (failure === 'send' && path === '/api/a2a' && init?.method === 'POST'))
      ) {
        rejected = true;
        return new Response(JSON.stringify({ message: 'Temporary failure' }), { status: 503 });
      }
      let body: unknown;
      if (path.endsWith('/cancel')) {
        item.cancellation_requested = true;
        body = { status: 'cancellation_requested' };
      } else if (path === '/api/conversations' && init?.method === 'POST') {
        const input = JSON.parse(init.body as string);
        current.name = input.name;
        current.role = 'foreman';
        body = { id: 'owner-1', name: input.name, role: 'foreman' };
      } else if (path.includes('/work-items/work-1')) body = item;
      else if (path.includes('/work-items')) body = { items: [item] };
      else if (path === '/api/a2a') {
        current.tasks[0] = { ...current.tasks[0], status: 'working', question: undefined };
        body = { jsonrpc: '2.0', id: 'send', result: { task: nativeTask(current.tasks[0]) } };
      } else if (path.includes('/tasks/')) body = current.tasks[0];
      else if (/\/conversations\/[^/?]+/.test(path))
        body = path.includes('expert-1') ? detail('expert-1') : current;
      else body = { items: [{ id: 'owner-1', name: 'Worker recovery', role: 'foreman' }] };
      return new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }),
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <App />
        <CurrentRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { calls, client };
}
it.each([
  ['/work-items/work-1', 'deleted', 'Deleted'],
  ['/work-items/work-1', 'error', 'Error'],
  ['/conversations/owner-1', 'deleted', 'Deleted'],
  ['/conversations/owner-1', 'error', 'Error'],
] as const)(
  'updates the sandbox lifecycle after Prepared on %s to %s',
  async (path, outcome, outcomeLabel) => {
    const { client } = setup(path);
    await screen.findAllByText('Prepared');
    const sandbox = () =>
      screen.getAllByText('Sandbox', { selector: 'dt' }).map((term) => term.parentElement!);
    expect(sandbox().length).toBeGreaterThan(0);
    for (const [status, label] of [
      ['deleting', 'Deleting'],
      [outcome, outcomeLabel],
    ] as const) {
      item.status = 'completed';
      item.sandbox = {
        status,
        ...(status === 'error' ? { error: 'Deletion could not be confirmed.' } : {}),
      };
      await act(async () => {
        await client.invalidateQueries();
      });
      await waitFor(() => {
        for (const fact of sandbox()) {
          expect(fact).toHaveTextContent(label);
          expect(fact).not.toHaveTextContent('Prepared');
        }
      });
      if (status === 'error') {
        expect(screen.getAllByText(/Deletion could not be confirmed/).length).toBeGreaterThan(0);
      }
    }
    client.clear();
  },
);
it.each(['/work-items/work-1', '/conversations/owner-1'])(
  'shows Unknown when sandbox status is unavailable on %s',
  async (path) => {
    const { client } = setup(path);
    await screen.findAllByText('Prepared');
    for (const sandbox of [{}, { status: null }, { status: '' }]) {
      item.sandbox = JSON.parse(JSON.stringify(sandbox));
      await act(async () => {
        await client.invalidateQueries();
      });
      await waitFor(() => {
        const facts = screen.getAllByText('Sandbox', { selector: 'dt' });
        expect(facts.length).toBeGreaterThan(0);
        for (const term of facts) {
          const fact = term.parentElement!;
          expect(fact).toHaveTextContent('Unknown');
          expect(fact.querySelector('svg.lucide-circle-question-mark')).toHaveAttribute(
            'aria-hidden',
            'true',
          );
        }
      });
    }
    client.clear();
  },
);

describe('operator workspace', () => {
  it('links the expert transcript while preserving the owning foreman', async () => {
    const user = userEvent.setup();
    setup('/conversations/owner-1');
    expect(
      await screen.findByRole('heading', { name: 'Worker recovery', level: 1 }),
    ).toBeInTheDocument();
    await user.click(await screen.findByRole('link', { name: /Specification/ }));
    expect(await screen.findByText('Read-only expert conversation')).toBeInTheDocument();
    expect(screen.getByRole('article', { name: 'Foreman message' })).toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: 'Message the foreman' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Return to foreman/ })).toHaveAttribute(
      'href',
      '/conversations/owner-1',
    );
  });
  it('shows actual role lanes and cancels only after confirmation', async () => {
    const user = userEvent.setup();
    const { calls } = setup('/work-items/work-1');
    expect(
      await screen.findByRole('heading', { name: 'Fix worker recovery', level: 1 }),
    ).toBeInTheDocument();
    const lanes = screen.getByRole('region', { name: 'Agent swim lanes' });
    expect(within(lanes).getByText('Specification')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Cancel work' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('Fix worker recovery')).toBeInTheDocument();
    expect(calls.filter((c) => c.path.endsWith('/cancel'))).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: 'Cancel this work' }));
    expect(await screen.findByText('Cancellation requested')).toBeInTheDocument();
    expect(calls.filter((c) => c.path.endsWith('/cancel'))).toHaveLength(1);
  });
  it('has no automated structural accessibility violations on the conversation view', async () => {
    setup('/conversations/owner-1');
    await screen.findByRole('heading', { name: 'Worker recovery', level: 1 });
    const results = await axe.run(document.body, {
      rules: { 'color-contrast': { enabled: false } },
    });
    expect(results.violations).toEqual([]);
  });
});

it('opens a full composer without creating a conversation until the first send', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  const { calls } = setup('/conversations');
  await user.click(screen.getAllByRole('button', { name: 'New conversation' })[0]);
  const composer = await screen.findByRole('textbox', { name: 'Message the foreman' });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(composer).toHaveFocus();
  expect(calls.filter((c) => c.body)).toHaveLength(0);
  await user.type(composer, 'Build a better worker recovery flow');
  await user.keyboard('{Enter}');
  expect(
    await screen.findByRole('heading', { name: 'Build a better worker recovery flow', level: 1 }),
  ).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Message the foreman' })).toHaveFocus();
  expect(screen.getByLabelText('Current route')).toHaveTextContent(/^\/conversations\/owner-1$/);
  const writes = calls
    .filter((c) => c.body)
    .map((c) => ({ path: c.path, body: JSON.parse(c.body!) }));
  expect(writes).toEqual([
    {
      path: '/api/conversations',
      body: { request_id: expect.any(String), name: 'Build a better worker recovery flow' },
    },
    {
      path: '/api/a2a',
      body: {
        jsonrpc: '2.0',
        id: expect.any(String),
        method: 'SendMessage',
        params: {
          message: {
            messageId: expect.any(String),
            contextId: 'owner-1',
            role: 'ROLE_USER',
            parts: [{ text: 'Build a better worker recovery flow' }],
          },
          configuration: { returnImmediately: true },
        },
      },
    },
  ]);
});
it('closes connected context when selecting an expert conversation', async () => {
  const user = userEvent.setup();
  setup('/conversations/owner-1');
  await screen.findByRole('link', { name: /Specification/ });
  await user.click(screen.getByRole('button', { name: 'Show connected team' }));
  const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('link', { name: /Specification/ }));
  await screen.findByText('Read-only expert conversation');
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});
it('retains cancellation-requested state after leaving and reopening the work item', async () => {
  const user = userEvent.setup();
  setup('/work-items/work-1');
  await screen.findByRole('button', { name: 'Cancel work' });
  await user.click(screen.getByRole('button', { name: 'Cancel work' }));
  await user.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel this work' }),
  );
  await screen.findByText('Cancellation requested');
  await user.click(screen.getByRole('link', { name: 'Work items' }));
  await user.click(await screen.findByRole('link', { name: /Fix worker recovery/ }));
  expect(await screen.findByRole('button', { name: 'Cancel work' })).toBeDisabled();
});

it('answers a native question on its original correlated message', async () => {
  const user = userEvent.setup();
  const { calls } = setup('/conversations/owner-1', true);
  await user.click(await screen.findByRole('radio', { name: 'Pull request' }));
  await user.click(screen.getByRole('button', { name: 'Send answers' }));
  await screen.findByRole('textbox', { name: 'Message the foreman' });
  const send = calls.find((call) => call.path === '/api/a2a');
  expect(send).toBeDefined();
  expect(JSON.parse(send!.body!)).toMatchObject({
    params: {
      message: {
        taskId: 'message-1',
        metadata: {
          'https://kagent.dev/extensions/hitl/v1': {
            type: 'ask_user_response',
            id: 'question-1',
            answers: [{ answer: ['Pull request'] }],
          },
        },
      },
    },
  });
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
});

it('keeps the first draft in the created conversation when delivery is uncertain', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  const { calls } = setup('/conversations/new', false, 'send');
  await user.type(
    await screen.findByRole('textbox', { name: 'Message the foreman' }),
    'Investigate the recovery path',
  );
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  await screen.findByRole('heading', { name: 'Investigate the recovery path', level: 1 });
  expect(await screen.findByText('Delivery unconfirmed')).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Message the foreman' })).toHaveValue('');
  expect(
    screen.getByText('Investigate the recovery path', { selector: '.markdown p' }),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Check again' })).toBeInTheDocument();
  expect(calls.filter((c) => c.path === '/api/a2a' && c.body)).toHaveLength(1);
});
it('preserves a draft and recovers the same session after uncertain creation', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  const { calls } = setup('/conversations/new', false, 'create');
  const composer = await screen.findByRole('textbox', { name: 'Message the foreman' });
  await user.type(composer, 'Recover without duplicate sessions');
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  await screen.findByText('Not sent');
  expect(composer).toHaveValue('');
  expect(calls.filter((c) => c.path === '/api/a2a' && c.body)).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: 'Retry send' }));
  await screen.findByRole('heading', { name: 'Recover without duplicate sessions', level: 1 });
  const creations = calls.filter((c) => c.path === '/api/conversations' && c.body);
  expect(creations).toHaveLength(2);
  expect(creations[0].body).toBe(creations[1].body);
});

it('keeps ordinary sends in the chat without navigating to a message anchor', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  setup('/conversations/owner-1');
  const input = await screen.findByRole('textbox', { name: 'Message the foreman' });
  await user.type(input, 'Continue the investigation');
  await user.keyboard('{Enter}');
  await waitFor(() => expect(input).toHaveValue(''));
  expect(input).toHaveFocus();
  expect(screen.getByLabelText('Current route')).toHaveTextContent(/^\/conversations\/owner-1$/);
});
