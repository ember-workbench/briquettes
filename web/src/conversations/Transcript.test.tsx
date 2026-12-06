import { render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { Transcript } from './Transcript';
import type { ConversationMessage } from '../api/client';

it('keeps the user boundary while sending status becomes execution status', () => {
  const message: ConversationMessage = {
    id: 'turn',
    conversation_id: 'owner',
    status: 'unspecified',
    entries: [{ id: 'request', role: 'user', kind: 'message', text: 'Please finish' }],
  };
  const delivery = {
    requestID: 'request',
    conversationID: 'owner',
    workHint: '',
    text: 'Please finish',
    createdAt: '',
    state: 'sending' as const,
  };
  const { rerender } = render(
    <Transcript role="foreman" messages={[message]} deliveries={[delivery]} />,
  );
  expect(screen.getByText('Sending…').closest('.turn-state')).toBeInTheDocument();
  rerender(
    <Transcript
      role="foreman"
      messages={[
        {
          ...message,
          status: 'working',
          entries: [...message.entries, { id: 'tool', role: 'agent', kind: 'tool', text: '{}' }],
        },
      ]}
      deliveries={[{ ...delivery, state: 'sent' }]}
    />,
  );
  expect(screen.queryByText('Sent')).not.toBeInTheDocument();
  const user = screen.getByRole('article', { name: 'You message' });
  expect(user.nextElementSibling).toHaveClass('turn-state');
  expect(user.nextElementSibling?.querySelector('.turn-line')).toBeInTheDocument();
  expect(screen.getByText('Working').closest('.turn-state')).toBeInTheDocument();
});

it('attributes tools and the following answer to the agent before any text arrives', () => {
  render(
    <Transcript
      role="foreman"
      messages={[
        {
          id: 'turn',
          conversation_id: 'owner',
          status: 'completed',
          entries: [
            { id: 'input', role: 'user', kind: 'message', text: 'Finish' },
            { id: 'call', role: 'agent', kind: 'tool', text: '{}' },
            { id: 'result', role: 'agent', kind: 'tool', text: '{}' },
            { id: 'answer', role: 'agent', kind: 'message', text: 'Done' },
          ],
        },
      ]}
    />,
  );
  const agent = screen.getByRole('article', { name: 'Foreman message' });
  expect(within(agent).getAllByText('Tool Activity')).toHaveLength(2);
  expect(
    within(agent)
      .getByText('Foreman')
      .compareDocumentPosition(within(agent).getAllByText('Tool Activity')[0]) &
      Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  expect(within(agent).getByText('Done')).toBeInTheDocument();
});

it('labels system notices separately from operator and agent messages', () => {
  render(
    <Transcript
      role="foreman"
      messages={[
        {
          id: 'notice',
          conversation_id: 'owner',
          status: 'completed',
          entries: [{ id: 'event', role: 'system', kind: 'message', text: 'Sandbox ready' }],
        },
      ]}
    />,
  );
  const notice = screen.getByRole('article', { name: 'System message' });
  expect(within(notice).getByText('System')).toBeInTheDocument();
  expect(within(notice).queryByText('AGENT')).not.toBeInTheDocument();
  expect(screen.queryByText('You')).not.toBeInTheDocument();
});

it('shows the agent byline for a tool-only turn and retains expansion when prose arrives', async () => {
  const user = userEvent.setup();
  const message: ConversationMessage = {
    id: 'tools-first',
    conversation_id: 'owner',
    status: 'working',
    entries: [{ id: 'call', role: 'agent', kind: 'tool', text: '{"args":{"command":"pwd"}}' }],
  };
  const { rerender } = render(<Transcript role="implement" messages={[message]} />);
  const agent = screen.getByRole('article', { name: 'Implementation message' });
  expect(within(agent).getByText('Implementation')).toBeInTheDocument();
  await user.click(within(agent).getByText('Tool Activity'));
  expect(agent.querySelector('details')).toHaveAttribute('open');
  rerender(
    <Transcript
      role="implement"
      messages={[
        {
          ...message,
          status: 'completed',
          entries: [
            ...message.entries,
            { id: 'answer', role: 'agent', kind: 'artifact', text: 'Finished' },
          ],
        },
      ]}
    />,
  );
  expect(screen.getAllByRole('article', { name: 'Implementation message' })).toHaveLength(1);
  expect(agent.querySelector('details')).toHaveAttribute('open');
  expect(within(agent).getByText('Finished')).toBeInTheDocument();
  expect(screen.getByText('Completed').closest('.turn-state')).toBeInTheDocument();
});
it('keeps canonical entry identities stable across a snapshot replacement', () => {
  const message: ConversationMessage = {
    id: 'message-1',
    conversation_id: 'owner',
    status: 'working',
    entries: [{ id: 'artifact-1', role: 'agent', kind: 'artifact', text: 'First answer' }],
  };
  const { rerender } = render(<Transcript messages={[message]} role="foreman" />);
  rerender(
    <Transcript
      messages={[
        {
          ...message,
          status: 'completed',
          entries: [{ ...message.entries[0], text: 'Final answer' }],
        },
      ]}
      role="foreman"
    />,
  );
  expect(screen.queryByText('First answer')).not.toBeInTheDocument();
  expect(screen.getAllByText('Final answer')).toHaveLength(1);
});
it('provides stable message anchors for swim-lane navigation', () => {
  render(
    <Transcript
      messages={[{ id: 'message-1', conversation_id: 'owner', status: 'completed', entries: [] }]}
      role="foreman"
    />,
  );
  expect(document.getElementById('message-message-1')).toBeInTheDocument();
});

it('scrolls only the transcript when following an explicit message link', () => {
  const outerScroll = vi.fn();
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (
    this: HTMLElement,
  ) {
    return {
      top: this.classList.contains('transcript') ? 100 : 600,
      height: this.classList.contains('transcript') ? 300 : 100,
    } as DOMRect;
  });
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
    configurable: true,
    value: outerScroll,
  });
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(300);
  render(
    <Transcript
      role="foreman"
      focusTask="target"
      messages={[{ id: 'target', conversation_id: 'owner', status: 'completed', entries: [] }]}
    />,
  );
  expect(screen.getByRole('region', { name: 'Conversation transcript' }).scrollTop).toBe(400);
  expect(outerScroll).not.toHaveBeenCalled();
  expect(document.getElementById('message-target')).toHaveFocus();
});

it.each([
  'private command arguments',
  'private tool output',
  '{"name":"private payload identity","response":"truncated',
])('shows normalized tool identity and preserves collapsed inspection: %s', async (text) => {
  const user = userEvent.setup();
  render(
    <Transcript
      role="implement"
      messages={[
        {
          id: 'message-1',
          conversation_id: 'owner',
          status: 'working',
          entries: [
            { id: 'tool-1', role: 'agent', kind: 'tool', tool_name: 'br_sandbox_bash', text },
          ],
        },
      ]}
    />,
  );
  const summary = screen.getByText('Tool Activity - br_sandbox_bash').closest('summary')!;
  const details = summary.closest('details')!;
  expect(summary).toHaveTextContent('Tool Activity - br_sandbox_bashInspect');
  expect(summary).not.toHaveTextContent('private');
  expect(details).not.toHaveAttribute('open');
  expect(details.querySelector('pre')).toBeNull();
  await user.click(summary);
  expect(details).toHaveAttribute('open');
  expect(details.querySelector('pre')?.textContent).toBe(text);
  await user.click(summary);
  expect(details).not.toHaveAttribute('open');
});

it.each([undefined, ''])(
  'uses a generic label when normalized identity is unavailable: %s',
  (tool_name) => {
    const text = '{"name":"payload identity","args":{"name":"argument identity"}}';
    render(
      <Transcript
        role="foreman"
        messages={[
          {
            id: 'message-1',
            conversation_id: 'owner',
            status: 'completed',
            entries: [{ id: 'tool-1', role: 'agent', kind: 'tool', tool_name, text }],
          },
        ]}
      />,
    );
    const summary = screen.getByText('Tool Activity').closest('summary')!;
    expect(summary).toHaveTextContent('Tool ActivityInspect');
    expect(summary).not.toHaveTextContent('identity');
    expect(summary.closest('details')).not.toHaveAttribute('open');
    expect(summary.closest('details')?.querySelector('pre')).toBeNull();
  },
);

it('renders nested MCP command results and file contents with real line breaks', async () => {
  const user = userEvent.setup();
  const output = '1\tpackage main\n2\tfunc main() {}\n';
  const text = JSON.stringify({
    id: 'call-1',
    name: 'br_sandbox_read_file',
    response: { result: { content: [{ type: 'text', text: output }], isError: false } },
  });
  render(
    <Transcript
      role="implement"
      messages={[
        {
          id: 'message-1',
          conversation_id: 'owner',
          status: 'completed',
          entries: [
            { id: 'tool-1', role: 'agent', kind: 'tool', tool_name: 'br_sandbox_read_file', text },
          ],
        },
      ]}
    />,
  );
  await user.click(screen.getByText('Tool Activity - br_sandbox_read_file'));
  expect([...document.querySelectorAll('pre')].some((pre) => pre.textContent === output)).toBe(
    true,
  );
  expect(screen.getByText('Result')).toBeInTheDocument();
  await user.click(screen.getByText('Raw payload'));
  expect(screen.getByLabelText('Raw tool payload').textContent).toBe(text);
});

it.each([
  {
    payload: { args: { command: 'printf "first\\nsecond\\n"\npwd' } },
    expected: 'printf "first\\nsecond\\n"\npwd',
  },
  {
    payload: {
      response: { result: { content: [{ type: 'text', text: '{\n  "enabled": true\n}\n' }] } },
    },
    expected: '{\n  "enabled": true\n}\n',
  },
  {
    payload: {
      response: {
        result: {
          content: [
            {
              type: 'text',
              text: JSON.stringify({
                handle: 'cmd-1',
                status: 'exited',
                output: 'first\nsecond\n',
                exit_code: 0,
                more_output: false,
              }),
            },
          ],
        },
      },
    },
    expected: 'first\nsecond\n',
  },
])(
  'preserves and copies commands, JSON files, and command receipt output: %j',
  async ({ payload, expected }) => {
    const user = userEvent.setup();
    render(
      <Transcript
        role="implement"
        messages={[
          {
            id: 'message-1',
            conversation_id: 'owner',
            status: 'completed',
            entries: [{ id: 'tool-1', role: 'agent', kind: 'tool', text: JSON.stringify(payload) }],
          },
        ]}
      />,
    );
    await user.click(screen.getByText('Tool Activity'));
    const block = [...document.querySelectorAll('.tool-value pre')].find(
      (pre) => pre.textContent === expected,
    );
    expect(block).toBeDefined();
    await user.click(block!.parentElement!.querySelector('button')!);
    expect(await navigator.clipboard.readText()).toBe(expected);
  },
);

it('expands and collapses all tools, overrides individual panels, and remembers the preference', async () => {
  const user = userEvent.setup();
  const messages: ConversationMessage[] = [
    {
      id: 'message-1',
      conversation_id: 'owner',
      status: 'working',
      entries: ['one', 'two'].map((id) => ({ id, role: 'agent', kind: 'tool', text: id })),
    },
  ];
  const panels = () => [...document.querySelectorAll('details.tool-entry')];
  const first = render(<Transcript role="implement" messages={messages} />);
  expect(panels().every((panel) => !panel.hasAttribute('open'))).toBe(true);
  await user.click(screen.getByRole('button', { name: 'Expand all tools' }));
  expect(panels().every((panel) => panel.hasAttribute('open'))).toBe(true);
  expect(localStorage.getItem('briquettes:tools-expanded')).toBe('true');
  await user.click(panels()[0].querySelector('summary')!);
  expect(panels()[0]).not.toHaveAttribute('open');
  expect(panels()[1]).toHaveAttribute('open');
  await user.click(screen.getByRole('button', { name: 'Expand all tools' }));
  expect(panels().every((panel) => panel.hasAttribute('open'))).toBe(true);
  first.unmount();
  const second = render(<Transcript role="implement" messages={messages} />);
  expect(panels().every((panel) => panel.hasAttribute('open'))).toBe(true);
  await user.click(screen.getByRole('button', { name: 'Collapse all tools' }));
  expect(panels().every((panel) => !panel.hasAttribute('open'))).toBe(true);
  expect(localStorage.getItem('briquettes:tools-expanded')).toBe('false');
  second.unmount();
  render(<Transcript role="implement" messages={messages} />);
  expect(panels().every((panel) => !panel.hasAttribute('open'))).toBe(true);
  localStorage.removeItem('briquettes:tools-expanded');
});

it('keeps tool controls usable when local storage is blocked', async () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new Error('Storage blocked');
  });
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new Error('Storage blocked');
  });
  const user = userEvent.setup();
  render(
    <Transcript
      role="implement"
      messages={[
        {
          id: 'message-1',
          conversation_id: 'owner',
          status: 'completed',
          entries: [{ id: 'tool-1', role: 'agent', kind: 'tool', text: '{}' }],
        },
      ]}
    />,
  );
  await user.click(screen.getByRole('button', { name: 'Expand all tools' }));
  expect(document.querySelector('details.tool-entry')).toHaveAttribute('open');
  expect(document.querySelector('.tool-value pre')).toHaveTextContent('{}');
  await user.click(screen.getByRole('button', { name: 'Collapse all tools' }));
  expect(document.querySelector('details.tool-entry')).not.toHaveAttribute('open');
});
