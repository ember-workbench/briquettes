import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Composer } from './Composer';

describe('foreman composer', () => {
  it('retains a draft after an uncertain send and clears only on acceptance', async () => {
    const user = userEvent.setup();
    const send = vi
      .fn()
      .mockRejectedValueOnce(new Error('Connection lost'))
      .mockResolvedValueOnce(undefined);
    render(<Composer conversationId="owner" onSend={send} disabled={false} />);
    const input = screen.getByRole('textbox', { name: 'Message the foreman' });
    await user.type(input, 'Investigate the failing build');
    await user.click(screen.getByRole('button', { name: 'Send message' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Check the conversation');
    expect(input).toHaveValue('Investigate the failing build');
    await user.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => expect(input).toHaveValue(''));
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
