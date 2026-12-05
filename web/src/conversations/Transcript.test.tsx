import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { Transcript } from './Transcript';
import type { ConversationMessage } from '../api/client';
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
  expect(details.querySelector('pre')?.textContent).toBe(text);
  await user.click(summary);
  expect(details).toHaveAttribute('open');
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
    expect(summary.closest('details')?.querySelector('pre')?.textContent).toBe(text);
  },
);
