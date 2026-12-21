import { describe, expect, it } from 'vitest';
import { profileAppearance } from './agent-profile';

describe('catalogue appearance', () => {
  it('keeps appearance tied to UID while names remain descriptive', () => {
    const first = profileAppearance('11111111-1111-4111-8111-111111111111', 'atlas-research');
    const renamed = profileAppearance('11111111-1111-4111-8111-111111111111', 'foreman');
    expect(first.label).toBe('Atlas Research');
    expect(renamed.label).toBe('Foreman');
    expect(renamed.color).toBe(first.color);
    expect(renamed.icon).toBe(first.icon);
    const replacement = profileAppearance('22222222-2222-4222-8222-222222222222', 'atlas-research');
    expect(replacement.label).toBe(first.label);
    expect([replacement.color, replacement.icon]).not.toEqual([first.color, first.icon]);
  });
});
