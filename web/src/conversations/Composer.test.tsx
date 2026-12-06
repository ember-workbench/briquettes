import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Composer } from './Composer';

describe('foreman composer', () => {
  it('clears immediately and preserves a newer draft while acceptance is pending', async () => {
    localStorage.clear();
    const user = userEvent.setup();
    let accept!: () => void;
    const send = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          accept = resolve;
        }),
    );
    render(<Composer conversationId="owner" onSend={send} disabled={false} />);
    const input = screen.getByRole('textbox', { name: 'Message the foreman' });
    await user.type(input, 'Investigate the failing build');
    await user.click(screen.getByRole('button', { name: 'Send message' }));
    expect(input).toHaveValue('');
    await user.type(input, 'A newer draft');
    expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
    accept();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Send message' })).toBeEnabled());
    expect(input).toHaveValue('A newer draft');
    expect(localStorage.getItem('briquettes:draft:owner')).toBe('A newer draft');
    expect(send).toHaveBeenCalledExactlyOnceWith('Investigate the failing build');
  });
  it('does not submit blank input or expose an expert message composer', () => {
    render(<Composer conversationId="expert" onSend={vi.fn()} disabled={true} />);
    expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  });
});

it('remains usable when browser draft storage is unavailable', () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new DOMException('Blocked', 'SecurityError');
  });
  render(<Composer conversationId="private-browser" onSend={vi.fn()} disabled={false} />);
  expect(screen.getByRole('textbox', { name: 'Message the foreman' })).toHaveValue('');
});

it('inserts a newline with Shift+Enter and sends the full draft with Enter', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  const send = vi.fn(async () => {});
  render(<Composer conversationId="multiline" onSend={send} disabled={false} />);
  const input = screen.getByRole('textbox', { name: 'Message the foreman' });
  await user.type(input, 'First line');
  await user.keyboard('{Shift>}{Enter}{/Shift}');
  await user.type(input, 'Second line');
  expect(input).toHaveValue('First line\nSecond line');
  expect(send).not.toHaveBeenCalled();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(input).toHaveValue(''));
  expect(send).toHaveBeenCalledExactlyOnceWith('First line\nSecond line');
});
it('does not send Enter while text input is composing', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  const send = vi.fn(async () => {});
  render(<Composer conversationId="composing" onSend={send} disabled={false} />);
  const input = screen.getByRole('textbox', { name: 'Message the foreman' });
  await user.type(input, 'Draft');
  fireEvent.keyDown(input, { key: 'Enter', code: 'Enter', isComposing: true });
  expect(send).not.toHaveBeenCalled();
  expect(input).toHaveValue('Draft');
  await user.keyboard('{Enter}');
  await waitFor(() => expect(input).toHaveValue(''));
});

it('keeps the composer focusable while a send is awaiting acceptance', async () => {
  localStorage.clear();
  const user = userEvent.setup();
  let accept!: () => void;
  const pending = new Promise<void>((resolve) => {
    accept = resolve;
  });
  render(<Composer conversationId="pending" onSend={() => pending} disabled={false} />);
  const input = screen.getByRole('textbox', { name: 'Message the foreman' });
  await user.type(input, 'Keep my focus');
  await user.keyboard('{Enter}');
  expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  expect(input).not.toBeDisabled();
  expect(input).toHaveFocus();
  accept();
  await waitFor(() => expect(input).toHaveValue(''));
  expect(input).toHaveFocus();
});
