import { Enum } from '@real-enums/core';
import type { IconNode } from '@ember-joinery/ember/components/icon';
import { Settings, UserRound } from 'lucide';
import { agentAppearance } from './agent-appearance';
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

  senderName(expertID: string, isForeman: boolean) {
    return TranscriptRole.match(this)
      .when([TranscriptRole.User], () =>
        isForeman ? 'You' : 'Foreman',
      )
      .when([TranscriptRole.Agent], () => agentAppearance(expertID, isForeman).label)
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

/** Keep consecutive Agent entries together and show all other entries separately. */
export function groupTranscriptEntries(entries: TranscriptEntry[]) {
  const groups: TranscriptEntry[][] = [];
  for (const entry of entries) {
    const previous = groups.at(-1);
    const role = TranscriptRole.valueFor(entry.role);
    if (role === TranscriptRole.Agent && previous?.[0]?.role === role.value) {
      previous.push(entry);
    } else {
      groups.push([entry]);
    }
  }
  return groups;
}

/** Supply stable entry keys and the visible text for a group of messages. */
export function transcriptMessageContent(entries: TranscriptEntry[], taskID: string) {
  const content = entries.map((entry) => ({
    ...entry,
    tool: TranscriptKind.valueFor(entry.kind) === TranscriptKind.Tool,
    key: JSON.stringify([taskID, entry.id]),
  }));
  return {
    text: content.filter((entry) => !entry.tool).map((entry) => entry.text).join('\n\n'),
    entries: content,
  };
}

export function findUserEntry(entries: readonly TranscriptEntry[] | undefined, messageID: string) {
  return entries?.find(
    (entry) => entry.role === TranscriptRole.User.value && entry.id === messageID,
  );
}
