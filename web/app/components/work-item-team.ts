import type { WorkItem } from '../api/client';
import { agentAppearance } from '../agent-appearance';

type Delegations = WorkItem['experts'][string]['delegations'];

function teamMember(name: string, id: string, workItemID: string, isForeman: boolean, requests: Delegations = []) {
  const appearance = agentAppearance(name, isForeman);
  return {
    ...appearance,
    id,
    initial: appearance.label.charAt(0),
    requests,
    identity: JSON.stringify([workItemID, name, id]),
  };
}

export type WorkItemTeamMember = ReturnType<typeof teamMember>;

export function workItemTeamMembers(item?: WorkItem) {
  if (!item) return [];
  const members = [teamMember(item.foreman.expert_id, item.foreman.session_id ?? '', item.id, true)];
  for (const [name, expert] of Object.entries(item.experts)) {
    members.push(teamMember(name, expert.session_id, item.id, false, expert.delegations));
  }
  return members;
}
