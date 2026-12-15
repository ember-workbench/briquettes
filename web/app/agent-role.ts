import { Enum } from '@real-enums/core';
import type { IconNode } from '@ember-joinery/ember/components/icon';
import { Braces, Diamond, Orbit, ScanEye, Server } from 'lucide';

export class AgentRole extends Enum {
  static readonly Foreman = AgentRole.of('foreman', Orbit);
  static readonly Specification = AgentRole.of('spec', Diamond, 'Specification');
  static readonly Implementation = AgentRole.of('implement', Braces, 'Implementation');
  static readonly Review = AgentRole.of('review', ScanEye);
  static readonly Platform = AgentRole.of('platform', Server);

  constructor(
    value: string,
    readonly icon: IconNode,
    private readonly displayLabel?: string,
  ) {
    super(value);
  }

  static override get values(): AgentRole[] {
    return super.values;
  }

  static displayName(value: string) {
    return this.valueFor(value)?.label ?? value;
  }

  override get label() {
    return this.displayLabel ?? super.label;
  }
}
