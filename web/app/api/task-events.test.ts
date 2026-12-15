import { expect, it } from 'vitest';
import { applyTaskEvent, taskView, type Task } from './tasks';
it('appends and replaces artifacts by stable identity across snapshots', () => {
  const initial: Task = {
    id: 'task',
    contextId: 'context',
    status: { state: 'TASK_STATE_WORKING' },
    history: [],
  };
  const apply = (previous: Task | undefined, event: Parameters<typeof applyTaskEvent>[1]) =>
    applyTaskEvent(previous, event, initial);
  let task = apply(undefined, { task: initial });
  task = apply(task, {
    artifactUpdate: {
      taskId: 'task',
      contextId: 'context',
      artifact: { artifactId: 'answer', parts: [{ text: 'Hello' }] },
    },
  });
  const identity = taskView(task!).entries[0].id;
  task = apply(task, {
    artifactUpdate: {
      taskId: 'task',
      contextId: 'context',
      append: true,
      artifact: { artifactId: 'answer', parts: [{ text: ' world' }] },
    },
  });
  expect(taskView(task!).entries).toEqual([
    { id: identity, role: 'agent', kind: 'artifact', text: 'Hello world' },
  ]);
  task = apply(task, {
    artifactUpdate: {
      taskId: 'task',
      contextId: 'context',
      artifact: { artifactId: 'answer', parts: [{ text: 'Replacement' }] },
    },
  });
  expect(taskView(task!).entries).toEqual([
    { id: identity, role: 'agent', kind: 'artifact', text: 'Replacement' },
  ]);
  task = apply(task, {
    statusUpdate: {
      taskId: 'task',
      contextId: 'context',
      status: { state: 'TASK_STATE_COMPLETED' },
    },
  });
  expect(taskView(task!).status).toBe('completed');
});

it('rejects an update for a different task or context before a snapshot arrives', () => {
  const expected = { id: 'task', contextId: 'context' };
  const status = { state: 'TASK_STATE_WORKING' } as const;
  for (const identity of [
    { taskId: 'another-task', contextId: 'context' },
    { taskId: 'task', contextId: 'another-context' },
  ]) {
    expect(() =>
      applyTaskEvent(undefined, { statusUpdate: { ...identity, status } }, expected),
    ).toThrow('Task event identity changed.');
  }
});
it('keeps message identity distinct from text and deduplicates repeated snapshots', () => {
  const task: Task = {
    id: 'task',
    contextId: 'context',
    status: { state: 'TASK_STATE_COMPLETED' },
    history: [
      { messageId: 'one', role: 'ROLE_USER', parts: [{ text: 'same' }] },
      { messageId: 'two', role: 'ROLE_USER', parts: [{ text: 'same' }] },
      { messageId: 'two', role: 'ROLE_USER', parts: [{ text: 'same' }] },
    ],
  };
  expect(taskView(task).entries.map((e) => e.id)).toEqual(['one', 'two']);
});
