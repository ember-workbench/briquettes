import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import axe from 'axe-core';
import { App } from '../app';
import { nativeSendResponse, idleTaskStream } from '../api/test-agent';
import type { ConversationDetail, TaskView } from '../api/client';

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}
const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
type Input = { request_id: string; text: string };
function setup(path = '/conversations/chat') {
  const current: ConversationDetail = { id: 'chat', name: 'Chat', role: 'foreman', tasks: [] };
  const posts: Input[] = [];
  const creates: unknown[] = [];
  let send = async (_input: Input): Promise<Response> => json(task('task', [], 'submitted'));
  let read: (() => Promise<Response>) | undefined;
  let create = async (): Promise<Response> => json({ id: 'chat', name: 'Chat', role: 'foreman' });
  vi.stubGlobal(
    'EventSource',
    class extends EventTarget {
      close() {}
    },
  );
  const fetcher = vi.fn(async (path: string, init?: RequestInit) => {
    if (path === '/api/a2a' && JSON.parse(init!.body as string).method === 'SubscribeToTask')
      return idleTaskStream(init?.signal);
    if (init?.method === 'POST') {
      if (path === '/api/conversations') {
        creates.push(JSON.parse(init.body as string));
        return create();
      }
      const native = JSON.parse(init.body as string).params.message;
      const input = {
        request_id: native.messageId,
        text: native.parts.map((p: { text?: string }) => p.text ?? '').join(''),
      } as Input;
      posts.push(input);
      return nativeSendResponse(await send(input));
    }
    if (path.includes('/work-items')) return json({ items: [] });
    if (path.includes('/tasks/')) return json(current.tasks[0] ?? task('task', []));
    if (path.startsWith('/api/conversations/chat')) return read ? read() : json(current);
    return json({ items: [{ id: 'chat', name: 'Chat', role: 'foreman' }] });
  });
  vi.stubGlobal('fetch', fetcher);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return {
    ...view,
    current,
    posts,
    creates,
    client,
    fetcher,
    send: (fn: typeof send) => {
      send = fn;
    },
    read: (fn: () => Promise<Response>) => {
      read = fn;
    },
    create: (fn: typeof create) => {
      create = fn;
    },
    refresh: async () => {
      await act(async () => {
        await client.invalidateQueries({ queryKey: ['conversation', 'chat'] });
      });
    },
  };
}
function task(id: string, inputs: Input[], status: TaskView['status'] = 'completed'): TaskView {
  return {
    id,
    context_id: 'chat',
    status,
    entries: inputs.map((i) => ({ id: i.request_id, role: 'user', kind: 'message', text: i.text })),
  };
}
async function submit(text = 'Run the check') {
  const user = userEvent.setup();
  const input = await screen.findByRole(
    'textbox',
    { name: 'Message the foreman' },
    { timeout: 5000 },
  );
  await user.type(input, text);
  await user.keyboard('{Enter}');
  return { user, input };
}
const transcript = () => within(screen.getByRole('region', { name: 'Conversation transcript' }));
// Re-query the region on each attempt: navigation can replace the transcript.
const findTranscriptStatus = (label: string) => waitFor(() => transcript().getByText(label));
const visible = (text = 'Run the check') => screen.getAllByText(text, { selector: '.markdown p' });

it('shows a slow send immediately, clears the composer, and blocks a second send', async () => {
  const app = setup();
  const ack = deferred<Response>();
  app.send(() => ack.promise);
  const { user, input } = await submit();
  expect(visible()).toHaveLength(1);
  expect(input).toHaveValue('');
  expect(screen.getByText('Sending…')).toBeInTheDocument();
  await user.type(input, 'New draft');
  await user.keyboard('{Enter}');
  expect(app.posts).toHaveLength(1);
  await act(async () => ack.resolve(json(task('provider-task', [], 'submitted'))));
  expect(await findTranscriptStatus('Queued')).toBeInTheDocument();
  expect(visible()).toHaveLength(1);
  expect(input).toHaveValue('New draft');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  expect(transcript().getByText('Queued').closest('[role="status"]')).toHaveAttribute(
    'aria-live',
    'polite',
  );
  expect(screen.queryByText(/Accepted by the provider/)).not.toBeInTheDocument();
  expect((await axe.run(document.body)).violations).toEqual([]);
});

it('retains local text across missing acknowledgment content, task omission and canonical reconciliation', async () => {
  const app = setup();
  app.send(async () => json(task('provider-task', [])));
  await submit();
  await findTranscriptStatus('Completed');
  await app.refresh();
  expect(visible()).toHaveLength(1);
  app.current.tasks = [task('provider-task', app.posts)];
  await app.refresh();
  expect(visible()).toHaveLength(1);
  app.current.tasks = [task('provider-task', [])];
  await app.refresh();
  expect(visible()).toHaveLength(1);
  app.current.tasks = [];
  await app.refresh();
  expect(visible()).toHaveLength(1);
});

it('keeps equal text as distinct requests and never reconciles by text', async () => {
  const app = setup();
  app.send(async (input) => json(task('task-' + input.request_id, [])));
  await submit('Same text');
  await findTranscriptStatus('Completed');
  await submit('Same text');
  await waitFor(() => expect(app.posts).toHaveLength(2));
  expect(app.posts[0].request_id).not.toBe(app.posts[1].request_id);
  app.current.tasks = [task('canonical-first', [app.posts[0]])];
  await app.refresh();
  expect(visible('Same text')).toHaveLength(2);
});

it.each(['network', 'server', 'malformed', 'incomplete'] as const)(
  'keeps %s delivery unconfirmed and Check again only reads',
  async (failure) => {
    const app = setup();
    app.send(async () => {
      if (failure === 'network') throw new TypeError('Lost response');
      if (failure === 'incomplete') return json({}, 202);
      if (failure === 'malformed') return new Response('not json', { status: 202 });
      return json({ jsonrpc: '2.0', id: 'send', error: { code: -32603, message: 'Unavailable' } });
    });
    const { user } = await submit();
    await screen.findByText('Delivery unconfirmed');
    expect(screen.queryByRole('button', { name: 'Retry send' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Check again' }));
    expect(visible()).toHaveLength(1);
    expect(app.posts).toHaveLength(1);
    app.current.tasks = [task('recovered-task', app.posts)];
    await user.click(screen.getByRole('button', { name: 'Check again' }));
    await findTranscriptStatus('Completed');
    expect(visible()).toHaveLength(1);
    expect(app.posts).toHaveLength(1);
  },
);

it('uses canonical acceptance that arrives before a lost send response', async () => {
  const app = setup();
  const ack = deferred<Response>();
  app.send(() => ack.promise);
  await submit();
  app.current.tasks = [task('provider-task', app.posts)];
  await app.refresh();
  await findTranscriptStatus('Completed');
  await act(async () => ack.reject(new TypeError('Lost response')));
  expect(transcript().getByText('Completed')).toBeInTheDocument();
  expect(screen.queryByText('Delivery unconfirmed')).not.toBeInTheDocument();
});

it('offers inline edit/retry for a definite busy rejection and preserves request identity', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  expect(screen.getByText(/Busy.*Edit or retry/)).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
  await user.clear(input);
  await user.type(input, 'Run the revised check');
  app.send(async (value) => json(task('accepted-task', [value])));
  await user.keyboard('{Enter}');
  await findTranscriptStatus('Completed');
  expect(app.posts).toHaveLength(2);
  expect(app.posts[1]).toEqual({
    request_id: app.posts[0].request_id,
    text: 'Run the revised check',
  });
  expect(visible('Run the revised check')).toHaveLength(1);
  expect(screen.queryByText('Not sent')).not.toBeInTheDocument();
});

it('does not overwrite a newer draft when recovering a rejected message', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  await user.type(input, 'Newer draft');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Newer draft');
  expect(screen.getByText(/A newer draft is already open/)).toBeInTheDocument();
});

it('shows the first message during creation and retains it and a newer draft through navigation', async () => {
  const app = setup('/conversations/new');
  const creation = deferred<Response>();
  const ack = deferred<Response>();
  app.create(() => creation.promise);
  app.send(() => ack.promise);
  const { user, input } = await submit('First message');
  expect(visible('First message')).toHaveLength(1);
  expect(screen.getByText('Sending…')).toBeInTheDocument();
  expect(app.posts).toHaveLength(0);
  await user.type(input, 'Next draft');
  await act(async () => creation.resolve(json({ id: 'chat', name: 'Chat', role: 'foreman' })));
  const nextInput = await screen.findByRole(
    'textbox',
    { name: 'Message the foreman' },
    { timeout: 5000 },
  );
  await waitFor(() => expect(app.posts).toHaveLength(1));
  await waitFor(() => expect(visible('First message')).toHaveLength(1));
  expect(nextInput).toHaveValue('Next draft');
  await act(async () => ack.reject(new TypeError('Lost response')));
  await screen.findByText('Delivery unconfirmed');
  expect(visible('First message')).toHaveLength(1);
  expect(nextInput).toHaveValue('Next draft');
});

it('shows creation failures inline and retries the same creation before sending once', async () => {
  const app = setup('/conversations/new');
  app.create(async () => json({ message: 'Creation unavailable' }, 503));
  const { user, input } = await submit('First message');
  await screen.findByText('Not sent');
  expect(screen.getByText(/No message was sent/)).toBeInTheDocument();
  expect(visible('First message')).toHaveLength(1);
  expect(input).toHaveValue('');
  expect(app.posts).toHaveLength(0);
  app.create(async () => json({ id: 'chat', name: 'Chat', role: 'foreman' }));
  await user.click(screen.getByRole('button', { name: 'Retry send' }));
  await findTranscriptStatus('Queued');
  expect(app.creates).toHaveLength(2);
  expect(app.creates[0]).toEqual(app.creates[1]);
  expect(app.posts).toHaveLength(1);
});

it('retains an uncertain message when leaving and returning to its conversation', async () => {
  const app = setup();
  app.send(async () => {
    throw new TypeError('Lost response');
  });
  const { user } = await submit();
  await screen.findByText('Delivery unconfirmed');
  await user.click(screen.getByRole('link', { name: /^Work items/ }));
  await user.click((await screen.findAllByRole('link', { name: 'Chat' }))[0]);
  await screen.findByText('Delivery unconfirmed');
  expect(visible()).toHaveLength(1);
  expect(app.posts).toHaveLength(1);
});

it.each(['active_incomplete', 'working'] as const)('preserves %s blocking', async (reason) => {
  const app = setup();
  if (reason === 'active_incomplete') app.current.active_incomplete = true;
  else app.current.tasks = [task('busy-task', [], 'working')];
  await app.refresh();
  const user = userEvent.setup();
  const input = await screen.findByRole(
    'textbox',
    { name: 'Message the foreman' },
    { timeout: 5000 },
  );
  await user.type(input, 'Wait for the agent');
  await user.keyboard('{Enter}');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  expect(app.posts).toHaveLength(0);
});

it('restores uncertain text after remount without sending it again', async () => {
  const app = setup();
  app.send(async () => {
    throw new TypeError('Lost response');
  });
  await submit();
  await screen.findByText('Delivery unconfirmed');
  app.unmount();
  const next = setup();
  await screen.findByText('Delivery unconfirmed');
  expect(visible()).toHaveLength(1);
  expect(next.posts).toHaveLength(0);
});

it('retains the first message while the created conversation history is still loading', async () => {
  const app = setup('/conversations/new');
  const history = deferred<Response>();
  app.read(() => history.promise);
  app.send(async () => json(task('provider-task', [])));
  await submit('First message');
  await findTranscriptStatus('Completed');
  expect(visible('First message')).toHaveLength(1);
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await act(async () => history.resolve(json(app.current)));
  expect(visible('First message')).toHaveLength(1);
});

it('supports another edit after rejection without restoring over a newer draft', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  await user.type(input, 'Newer draft');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Newer draft');
  await user.clear(input);
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
  await user.keyboard('{Enter}');
  await screen.findByText('Not sent');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
  expect(app.posts).toHaveLength(2);
  expect(app.posts[0].request_id).toBe(app.posts[1].request_id);
});

it('retains recovery text in memory when browser storage cannot be read or written', async () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new DOMException('Blocked');
  });
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new DOMException('Blocked');
  });
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  expect(visible()).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
});

it('appends an ordinary continuation after the existing entries of its encompassing task', async () => {
  const app = setup();
  const prior = { request_id: 'original-entry', text: 'Original request' };
  app.current.tasks = [task('existing-task', [prior], 'input_required')];
  app.send(async () => json(task('existing-task', [prior], 'submitted')));
  await app.refresh();
  await submit('Continuation');
  await waitFor(() => expect(screen.queryByText('Sending…')).not.toBeInTheDocument());
  await findTranscriptStatus('Needs your input');
  const entries = screen.getAllByRole('article', { name: 'You message' });
  expect(entries).toHaveLength(2);
  expect(within(entries[0]).getByText('Original request')).toBeInTheDocument();
  expect(within(entries[1]).getByText('Continuation')).toBeInTheDocument();
});

it('transfers a newer draft to the created conversation and preserves it after leaving and returning', async () => {
  const app = setup('/conversations/new');
  const creation = deferred<Response>();
  app.create(() => creation.promise);
  app.send(async (input) => json(task('accepted-task', [input])));
  const { user, input } = await submit('First message');
  await user.type(input, 'Next draft');
  await act(async () => creation.resolve(json({ id: 'chat', name: 'Chat', role: 'foreman' })));
  await findTranscriptStatus('Completed');
  expect(screen.getByRole('textbox', { name: 'Message the foreman' })).toHaveValue('Next draft');
  await user.click(screen.getByRole('link', { name: /^Work items/ }));
  await user.click((await screen.findAllByRole('link', { name: 'Chat' }))[0]);
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue(
    'Next draft',
  );
  expect(localStorage.getItem('briquettes:draft:chat')).toBe('Next draft');
  expect(localStorage.getItem('briquettes:draft:new-conversation')).toBeNull();
  await user.click(screen.getByRole('button', { name: 'New conversation' }));
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue('');
  expect(app.posts).toHaveLength(1);
});

it('consumes edit recovery after successful retry so a composer remount cannot restore accepted text', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
  app.send(async (value) => json(task('accepted-task', [value])));
  await user.click(screen.getByRole('button', { name: 'Send message' }));
  await findTranscriptStatus('Completed');
  expect(input).toHaveValue('');

  const question = task('accepted-task', [app.posts[1]], 'input_required');
  question.question = {
    id: 'question-1',
    questions: [{ text: 'Continue?', choices: ['Yes'], multiple: false }],
  };
  app.current.tasks = [question];
  await app.refresh();
  await screen.findByRole('button', { name: 'Send answers' });
  expect(screen.queryByRole('textbox', { name: 'Message the foreman' })).not.toBeInTheDocument();
  app.current.tasks = [task('accepted-task', [app.posts[1]])];
  await app.refresh();
  const remounted = await screen.findByRole('textbox', { name: 'Message the foreman' });
  expect(remounted).toHaveValue('');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  await user.click(remounted);
  await user.keyboard('{Enter}');
  expect(app.posts).toHaveLength(2);
  expect(app.posts[0].request_id).toBe(app.posts[1].request_id);
});

it('preserves an existing destination draft and keeps an untransferred source draft available', async () => {
  const app = setup('/conversations/new');
  const creation = deferred<Response>();
  app.create(() => creation.promise);
  app.send(async (input) => json(task('accepted-task', [input])));
  const { user, input } = await submit('First message');
  await user.type(input, 'Next draft');
  localStorage.setItem('briquettes:draft:chat', 'Destination draft');
  await act(async () => creation.resolve(json({ id: 'chat', name: 'Chat', role: 'foreman' })));
  await findTranscriptStatus('Completed');
  expect(screen.getByRole('textbox', { name: 'Message the foreman' })).toHaveValue(
    'Destination draft',
  );
  await user.click(screen.getByRole('link', { name: /^Work items/ }));
  await user.click((await screen.findAllByRole('link', { name: 'Chat' }))[0]);
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue(
    'Destination draft',
  );
  await user.click(screen.getByRole('button', { name: 'New conversation' }));
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue(
    'Next draft',
  );
  expect(app.posts).toHaveLength(1);
});

it('does not restore pending recovery after canonical acceptance makes a rejection ineligible for editing', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  await user.type(input, 'Newer draft');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Newer draft');
  await user.clear(input);
  const question = task('accepted-task', [app.posts[0]], 'input_required');
  question.question = {
    id: 'question-1',
    questions: [{ text: 'Continue?', choices: ['Yes'], multiple: false }],
  };
  app.current.tasks = [question];
  await app.refresh();
  await screen.findByRole('button', { name: 'Send answers' });
  await findTranscriptStatus('Needs your input');
  app.current.tasks = [task('accepted-task', [app.posts[0]])];
  await app.refresh();
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue('');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  expect(app.posts).toHaveLength(1);
});

it('consumes an applied edit even if the operator clears it before a composer remount', async () => {
  const app = setup();
  app.send(async () =>
    json({ jsonrpc: '2.0', id: 'send', error: { code: -32602, message: 'Busy' } }),
  );
  const { user, input } = await submit();
  await screen.findByText('Not sent');
  await user.click(screen.getByRole('button', { name: 'Edit message' }));
  expect(input).toHaveValue('Run the check');
  await user.clear(input);
  const question = task('other-task', [], 'input_required');
  question.question = {
    id: 'question-1',
    questions: [{ text: 'Continue?', choices: ['Yes'], multiple: false }],
  };
  app.current.tasks = [question];
  await app.refresh();
  await screen.findByRole('button', { name: 'Send answers' });
  app.current.tasks = [];
  await app.refresh();
  expect(await screen.findByRole('textbox', { name: 'Message the foreman' })).toHaveValue('');
  expect(screen.getByText('Not sent')).toBeInTheDocument();
  expect(app.posts).toHaveLength(1);
});
