import type { WorkItem } from '../api/client';
import { agentAppearance } from '../agent-appearance';

import { WorkStartupReason, WorkStatus } from '../status';

type Delegations = WorkItem['experts'][string]['delegations'];

export function foremanContext(item?: WorkItem) {
  if (!item) {
    return undefined;
  }
  const status = WorkStatus.valueFor(item.status);
  if (status === WorkStatus.Pending || status === WorkStatus.Failed) {
    return undefined;
  }
  return item.foreman.session_id;
}

function foremanStartup(item: WorkItem) {
  const status = WorkStatus.valueFor(item.status);
  const reason = item.status_reason && WorkStartupReason.valueFor(item.status_reason);
  if (status === WorkStatus.Pending && reason === WorkStartupReason.Pending) {
    return 'Starting conversation…';
  }
  if (status === WorkStatus.Failed && reason === WorkStartupReason.Failed) {
    return 'The Foreman conversation could not start.';
  }
  return undefined;
}

function teamMember({
  name,
  id,
  workItemID,
  isForeman,
  requests = [],
  startup,
}: {
  name: string;
  id: string | undefined;
  workItemID: string;
  isForeman: boolean;
  requests?: Delegations;
  startup?: string;
}) {
  const appearance = agentAppearance(name, isForeman);
  return {
    ...appearance,
    id,
    initial: appearance.label.charAt(0),
    requests,
    startup,
    identity: JSON.stringify([workItemID, name, id]),
  };
}

export type WorkItemTeamMember = ReturnType<typeof teamMember>;

export function workItemTeamMembers(item?: WorkItem) {
  if (!item) {
    return [];
  }
  const members = [
    teamMember({
      name: item.foreman.expert_id,
      id: foremanContext(item),
      workItemID: item.id,
      isForeman: true,
      startup: foremanStartup(item),
    }),
  ];
  for (const [name, expert] of Object.entries(item.experts)) {
    members.push(
      teamMember({
        name,
        id: expert.session_id,
        workItemID: item.id,
        isForeman: false,
        requests: expert.delegations,
      }),
    );
  }
  return members;
}
