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
        metadata: { 'kagent.dev/a2a/timeline-position': '2026-12-12T12:00:01Z' },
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
  expect(view.entries[2].created_at).toBeUndefined();
  expect(view.status).toBe('working');
});
