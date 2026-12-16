import { Enum } from '@real-enums/core';
import type { IconNode } from '@ember-joinery/ember/components/icon';
import { Settings, UserRound } from 'lucide';
import { agentAppearance, FOREMAN_ROLE } from './agent-role';
import type { components } from './api/schema';

export type TranscriptEntry = components['schemas']['TranscriptEntry'];

export class TranscriptRole extends Enum {
  static readonly User = TranscriptRole.of('user', UserRound);
  static readonly Agent = TranscriptRole.of('agent');
  static readonly System = TranscriptRole.of('system', Settings);
  static readonly Unknown = TranscriptRole.of('unknown');

  constructor(
    value: string,
    readonly icon?: IconNode,
  ) {
    super(value);
  }

  get entryStyle() {
    return this === TranscriptRole.Unknown ? TranscriptRole.Agent.value : this.value;
  }

  senderName(conversationRole: string) {
    return TranscriptRole.match(this)
      .when([TranscriptRole.User], () =>
        conversationRole === FOREMAN_ROLE ? 'You' : agentAppearance(FOREMAN_ROLE).label,
      )
      .when([TranscriptRole.Agent], () => agentAppearance(conversationRole).label)
      .when([TranscriptRole.System], (role) => role.label)
      .when([TranscriptRole.Unknown], () => 'Unknown sender')
      .exhaustive();
  }
}

export class TranscriptKind extends Enum {
  static readonly Message = TranscriptKind.of('message');
  static readonly Artifact = TranscriptKind.of('artifact');
  static readonly Tool = TranscriptKind.of('tool');
}

export function findUserEntry(entries: readonly TranscriptEntry[] | undefined, messageID: string) {
  return entries?.find(
    (entry) => entry.role === TranscriptRole.User.value && entry.id === messageID,
  );
}
