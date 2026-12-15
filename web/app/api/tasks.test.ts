import { expect, it } from 'vitest';
import { taskView, type Task } from './tasks';

it('keeps unknown timeline slots stable and hides Briquettes notices', () => {
  const task: Task = {
    id: 'task',
    contextId: 'context',
    status: { state: 'TASK_STATE_WORKING' },
    metadata: { 'kagent.dev/a2a/task-created-at': 'not-a-date' },
    history: [
      {
        messageId: 'late',
        role: 'ROLE_AGENT',
        parts: [{ text: 'Later' }],
        metadata: { 'kagent.dev/a2a/timeline-position': '2026-12-12T12:00:02Z' },
      },
      { messageId: 'unknown', role: 'ROLE_AGENT', parts: [{ text: 'Unknown' }] },
      {
        messageId: 'invalid',
        role: 'ROLE_AGENT',
        parts: [{ text: 'Invalid' }],
        metadata: { 'kagent.dev/a2a/timeline-position': '2026-02-30T12:00:00Z' },
      },
      {
        messageId: 'early',
        role: 'ROLE_USER',
        parts: [{ text: 'Earlier' }],
        metadata: { 'kagent.dev/a2a/timeline-position': '2026-12-12T08:00:01.1234567890-04:00' },
      },
      {
        messageId: 'notice',
        role: 'ROLE_USER',
        parts: [{ text: 'Sandbox ready' }],
        metadata: { 'briquettes/speaker': 'system' },
      },
    ],
  };
  const view = taskView(task);
  expect(view.created_at).toBeUndefined();
  expect(view.entries.map((e) => e.id)).toEqual(['early', 'unknown', 'invalid', 'late']);
  expect(view.entries[0].created_at).toBe('2026-12-12T08:00:01.1234567890-04:00');
  expect(view.entries[2].created_at).toBeUndefined();
  expect(view.status).toBe('working');
});

it.each([
  ['TASK_STATE_SUBMITTED', 'submitted'],
  ['TASK_STATE_WORKING', 'working'],
  ['TASK_STATE_INPUT_REQUIRED', 'input_required'],
  ['TASK_STATE_AUTH_REQUIRED', 'auth_required'],
  ['TASK_STATE_COMPLETED', 'completed'],
  ['TASK_STATE_FAILED', 'failed'],
  ['TASK_STATE_CANCELED', 'canceled'],
  ['TASK_STATE_REJECTED', 'rejected'],
  ['TASK_STATE_UNSPECIFIED', 'unspecified'],
  ['TASK_STATE_NEW', 'unspecified'],
  ['constructor', 'unspecified'],
])('projects provider state %s to the expected task status', (state, expected) => {
  const task = { id: 'task', contextId: 'context', status: { state } } as Task;
  expect(taskView(task).status).toBe(expected);
});

it('projects required input with default choices and flags unsupported requests', () => {
  const task: Task = {
    id: 'task',
    contextId: 'context',
    status: {
      state: 'TASK_STATE_INPUT_REQUIRED',
      message: {
        messageId: 'question',
        role: 'ROLE_AGENT',
        parts: [],
        metadata: {
          'https://kagent.dev/extensions/hitl/v1': {
            id: 'request',
            type: 'ask_user_request',
            questions: [{ question: 'What should we do?', multiple: false }],
          },
        },
      },
    },
  };
  expect(taskView(task).question).toEqual({
    id: 'request',
    questions: [{ text: 'What should we do?', multiple: false, choices: [] }],
  });
  const metadata = task.status.message!.metadata!;
  metadata['https://kagent.dev/extensions/hitl/v1'] = {
    id: 'request',
    type: 'ask_user_request',
    questions: [{ question: 'What should we do?', multiple: false, choices: [42] }],
  };
  expect(taskView(task)).toMatchObject({ input_unsupported: true });
  expect(taskView(task).question).toBeUndefined();
  delete metadata['https://kagent.dev/extensions/hitl/v1'];
  expect(taskView(task).input_unsupported).toBeUndefined();
});
