import type { WorkItem } from '../api/client';
import { agentAppearance, FOREMAN_ROLE } from '../agent-role';

type ExpertTasks = WorkItem['experts'][string]['tasks'];

function teamMember(name: string, id: string, scope?: string, requests: ExpertTasks = []) {
  const appearance = agentAppearance(name);
  return {
    ...appearance,
    id,
    initial: appearance.label.charAt(0),
    requests,
    identity: JSON.stringify([scope, name, id]),
  };
}

export type WorkItemTeamMember = ReturnType<typeof teamMember>;

export function workItemTeamMembers(item?: WorkItem, foremanSessionID?: string) {
  const foreman = item?.foreman.session_id ?? foremanSessionID;
  const members = foreman ? [teamMember(FOREMAN_ROLE, foreman, item?.id)] : [];
  for (const [name, expert] of Object.entries(item?.experts ?? {})) {
    members.push(teamMember(name, expert.session_id, item?.id, expert.tasks));
  }
  return members;
}
