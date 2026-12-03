import { useId, useState } from 'react';
import type { components } from '../api/schema';
type Answer = components['schemas']['QuestionAnswer'];
export function QuestionForm({
  request,
  onAnswer,
  disabled,
}: {
  request: components['schemas']['QuestionRequest'];
  onAnswer: (answer: Answer) => Promise<void>;
  disabled: boolean;
}) {
  const prefix = useId();
  const [selected, setSelected] = useState<string[][]>(() => request.questions.map(() => []));
  const [text, setText] = useState<string[]>(() => request.questions.map(() => ''));
  const [sending, setSending] = useState(false);
  const [error, setError] = useState('');
  const answers = selected.map((values, index) =>
    text[index].trim()
      ? request.questions[index].multiple
        ? [...values, text[index].trim()]
        : [text[index].trim()]
      : values,
  );
  return (
    <form
      className="question-form"
      onSubmit={async (event) => {
        event.preventDefault();
        if (answers.some((a) => !a.length) || disabled || sending) return;
        setSending(true);
        setError('');
        try {
          await onAnswer({ question_id: request.id, answers });
        } catch {
          setError(
            'Delivery could not be confirmed. Check the conversation before sending these answers again.',
          );
        } finally {
          setSending(false);
        }
      }}
    >
      <h2>The foreman needs your input</h2>
      {request.questions.map((question, index) => (
        <fieldset key={index} disabled={disabled || sending}>
          <legend>{question.text}</legend>
          {question.choices.map((choice) => (
            <label className="question-choice" key={choice}>
              <input
                type={question.multiple ? 'checkbox' : 'radio'}
                name={`${prefix}-${index}`}
                checked={selected[index].includes(choice)}
                onChange={(event) => {
                  setSelected((previous) =>
                    previous.map((values, i) =>
                      i !== index
                        ? values
                        : question.multiple
                          ? event.target.checked
                            ? [...values, choice]
                            : values.filter((value) => value !== choice)
                          : [choice],
                    ),
                  );
                  if (!question.multiple)
                    setText((previous) => previous.map((value, i) => (i === index ? '' : value)));
                }}
              />
              {choice}
            </label>
          ))}
          <label className="question-free-text">
            <span>{question.choices.length ? 'Or answer in your own words' : 'Your answer'}</span>
            <textarea
              rows={2}
              value={text[index]}
              onChange={(event) => {
                setText((previous) =>
                  previous.map((value, i) => (i === index ? event.target.value : value)),
                );
                if (!question.multiple)
                  setSelected((previous) => previous.map((value, i) => (i === index ? [] : value)));
              }}
            />
          </label>
        </fieldset>
      ))}
      {error && (
        <p role="alert" className="error-text">
          {error}
        </p>
      )}
      <div className="question-actions">
        <button
          className="button primary"
          disabled={disabled || sending || answers.some((a) => !a.length)}
        >
          {sending ? 'Sending…' : 'Send answers'}
        </button>
      </div>
    </form>
  );
}
