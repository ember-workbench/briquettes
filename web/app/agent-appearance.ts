import { Orbit, UserRound } from 'lucide';

const expertColors = ['blue', 'green', 'amber', 'teal'];

export function agentAppearance(expertID: string, isForeman: boolean) {
  if (isForeman) {
    return { label: 'Foreman', icon: Orbit, style: 'foreman' };
  }

  const label = expertID
    .split(/[-_.\s]+/u)
    .filter(Boolean)
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ');
  const color = Array.from(expertID).reduce((sum, char) => sum + char.charCodeAt(0), 0);
  return {
    label: label === 'Foreman' ? 'Foreman (expert)' : label || 'Expert',
    icon: UserRound,
    style: expertColors[color % expertColors.length],
  };
}
