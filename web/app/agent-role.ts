import type { IconNode } from '@ember-joinery/ember/components/icon';
import { Braces, Diamond, Orbit, ScanEye, Server, UserRound } from 'lucide';

export const FOREMAN_ROLE = 'foreman';

const presets = new Map<string, { label: string; icon: IconNode }>([
  [FOREMAN_ROLE, { label: 'Foreman', icon: Orbit }],
  ['spec', { label: 'Specification', icon: Diamond }],
  ['implement', { label: 'Implementation', icon: Braces }],
  ['review', { label: 'Review', icon: ScanEye }],
  ['platform', { label: 'Platform', icon: Server }],
]);

export function agentAppearance(name: string) {
  const preset = presets.get(name);
  if (preset) return { ...preset, style: name };

  const label = name
    .split(/[-_\s]+/u)
    .filter(Boolean)
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ');
  return { label: label || 'Expert', icon: UserRound, style: 'expert' };
}
