import { expect, it } from 'vitest';
import type { WorkItem } from '../api/client';
import { workItemTeamMembers } from './work-item-team';

const workItem = {
  id: 'work-1',
  foreman: { expert_id: 'lead', session_id: 'foreman-session' },
  title: 'Prepare release',
  description: 'Review the release before deployment.',
  repository: {
    id: '1',
    name: 'example',
    url: 'https://github.com/example/project',
    base_branch: 'main',
  },
  status: 'open',
  sandbox_template: { id: '12345678-1234-4234-8234-123456789abc', name: 'development' },
  experts: {},
} satisfies WorkItem;

const request = { delegation_id: 'request-1' };

it('shows the foreman after the work item is loaded', () => {
  expect(workItemTeamMembers(undefined)).toEqual([]);
  expect(workItemTeamMembers(workItem)).toMatchObject([
    { id: 'foreman-session', label: 'Foreman' },
  ]);
});

it('uses the assigned expert keys for pending and linked members', () => {
  const members = workItemTeamMembers({
    ...workItem,
    experts: {
      spec: { session_id: '', delegations: [request] },
      'release-engineer': { session_id: 'release-session', delegations: [] },
    },
  });

  expect(members).toMatchObject([
    { id: 'foreman-session', label: 'Foreman' },
    { id: '', label: 'Spec', requests: [request] },
    { id: 'release-session', label: 'Release Engineer', initial: 'R' },
  ]);
});

it('changes the observer key when an expert gains its session', () => {
  const [foreman, pending] = workItemTeamMembers({
    ...workItem,
    experts: { review: { session_id: '', delegations: [request] } },
  });
  const [sameForeman, linked] = workItemTeamMembers({
    ...workItem,
    experts: { review: { session_id: 'review-session', delegations: [request] } },
  });

  expect(linked).toMatchObject({
    id: 'review-session',
    label: pending.label,
    requests: pending.requests,
  });
  expect(linked.identity).not.toBe(pending.identity);
  expect(sameForeman.identity).toBe(foreman.identity);
});
