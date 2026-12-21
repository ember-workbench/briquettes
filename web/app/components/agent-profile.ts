import { Bot, Compass, Orbit, Sparkles } from 'lucide';

const PROFILE_COLORS = ['blue', 'green', 'amber', 'teal', 'foreman'];
const PROFILE_ICONS = [Bot, Compass, Orbit, Sparkles];
const ID_HASH_PRIME = 16777619;
const ID_HASH_OFFSET = 2166136261;

/** Derive one appearance from resource identity, independently of names and team roles. */
export function profileAppearance(id: string, name: string) {
  const hash = Array.from(id).reduce(
    (value, char) => Math.imul(value ^ char.charCodeAt(0), ID_HASH_PRIME) >>> 0,
    ID_HASH_OFFSET,
  );
  return {
    initial: name.charAt(0).toUpperCase(),
    label: name
      .split(/[-_.\s]+/u)
      .filter(Boolean)
      .map((word) => word[0]?.toUpperCase() + word.slice(1))
      .join(' '),
    color: PROFILE_COLORS[hash % PROFILE_COLORS.length],
    icon: PROFILE_ICONS[hash % PROFILE_ICONS.length]!,
  };
}
