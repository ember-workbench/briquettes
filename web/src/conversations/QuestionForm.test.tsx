import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { QuestionForm } from './QuestionForm';
it('submits correlated positional answers and preserves them on failure', async () => {
  const user = userEvent.setup();
  const send = vi.fn().mockRejectedValueOnce(new Error('uncertain')).mockResolvedValue(undefined);
  render(
    <QuestionForm
      request={{
        id: 'question-1',
        questions: [
          { text: 'Delivery?', choices: ['Pull request', 'Branch'], multiple: false },
          { text: 'Anything else?', choices: [], multiple: false },
        ],
      }}
      onAnswer={send}
      disabled={false}
    />,
  );
  await user.click(screen.getByRole('radio', { name: 'Pull request' }));
  await user.type(screen.getAllByRole('textbox')[1], 'Keep it small');
  await user.click(screen.getByRole('button', { name: 'Send answers' }));
  expect(send).toHaveBeenCalledWith({
    question_id: 'question-1',
    answers: [['Pull request'], ['Keep it small']],
  });
  expect(await screen.findByRole('alert')).toHaveTextContent('Check the conversation');
  expect(screen.getByRole('radio', { name: 'Pull request' })).toBeChecked();
});
