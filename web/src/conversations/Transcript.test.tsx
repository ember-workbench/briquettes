import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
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
