import { expect, it } from 'vitest';
import type { WorkItem } from '../api/client';
import { workItemTeamMembers } from './work-item-team';

const caller = { actor_name: 'foreman', actor_id: 'foreman-actor' };
const workItem = {
  id: 'work-1',
  caller,
  foreman: { actor_id: caller.actor_id, session_id: 'foreman-session' },
  title: 'Prepare release',
  description: 'Review the release before deployment.',
  repository: { name: 'example', url: 'https://github.com/example/project', base_branch: 'main' },
  status: 'open',
  experts: {},
} satisfies WorkItem;

const request = { task_id: 'request-1', caller };

it('shows the foreman alone before a work item exists and before the first assignment', () => {
  expect(workItemTeamMembers(undefined, 'new-session')).toMatchObject([
    { id: 'new-session', label: 'Foreman' },
  ]);
  expect(workItemTeamMembers(workItem)).toMatchObject([
    { id: 'foreman-session', label: 'Foreman' },
  ]);
});

it('uses the assigned expert keys for pending and linked members', () => {
  const members = workItemTeamMembers({
    ...workItem,
    experts: {
      spec: { session_id: '', tasks: [request] },
      'release-engineer': { session_id: 'release-session', tasks: [] },
    },
  });

  expect(members).toMatchObject([
    { id: 'foreman-session', label: 'Foreman' },
    { id: '', label: 'Specification', style: 'spec', requests: [request] },
    { id: 'release-session', label: 'Release Engineer', style: 'expert', initial: 'R' },
  ]);
});

it('changes the observer key when an expert gains its session', () => {
  const [foreman, pending] = workItemTeamMembers({
    ...workItem,
    experts: { review: { session_id: '', tasks: [request] } },
  });
  const [sameForeman, linked] = workItemTeamMembers({
    ...workItem,
    experts: { review: { session_id: 'review-session', tasks: [request] } },
  });

  expect(linked).toMatchObject({
    id: 'review-session',
    label: pending.label,
    requests: pending.requests,
  });
  expect(linked.identity).not.toBe(pending.identity);
  expect(sameForeman.identity).toBe(foreman.identity);
});
