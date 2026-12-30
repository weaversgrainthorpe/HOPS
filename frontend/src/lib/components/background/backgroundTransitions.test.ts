import { describe, it, expect, vi } from 'vitest';
import { BACKGROUND_TRANSITIONS } from '#lib/generated/lists.ts';
import { isKnownTransition, isTransitionAlias, slideshowTransition, TRANSITION_ALIASES, randomTransition, RANDOM_POOL } from './backgroundTransitions';

describe('slideshow transitions', () => {
  it('keeps a known name', () => {
    expect(slideshowTransition('kenburns')).toBe('kenburns');
    expect(slideshowTransition('none')).toBe('none');
    expect(slideshowTransition('random')).toBe('random');
  });

  it('uses crossfade for an unknown, absent or non-string name', () => {
    for (const v of ['FADE', 'sparkle', 'constructor', '', undefined, null, 3, {}]) expect(slideshowTransition(v)).toBe('crossfade');
  });

  it('"fade" (3.0.0 Sample) is a known old name for crossfade, not an unknown one', () => {
    expect(slideshowTransition('fade')).toBe('crossfade');
    expect(isKnownTransition('fade')).toBe(true);
    expect(isTransitionAlias('fade')).toBe(true);
    expect(isTransitionAlias('crossfade')).toBe(false);
    expect(isTransitionAlias('FADE')).toBe(false);
    expect(isTransitionAlias('toString')).toBe(false);
    // Every alias stands for a name HOPS draws.
    for (const to of Object.values(TRANSITION_ALIASES)) expect(slideshowTransition(to)).toBe(to);
  });

  it('calls only unknown stored names unknown', () => {
    expect(isKnownTransition('FADE')).toBe(false);
    expect(isKnownTransition('sparkle')).toBe(false);
    expect(isKnownTransition('toString')).toBe(false);
    expect(isKnownTransition(7)).toBe(false);
    expect(isKnownTransition('curtain')).toBe(true);
    expect(isKnownTransition(undefined)).toBe(true);
    expect(isKnownTransition('')).toBe(true);
  });

  it('random never picks random or none', () => {
    for (let i = 0; i < 200; i++) expect(RANDOM_POOL).toContain(randomTransition());
    expect(RANDOM_POOL).not.toContain('random');
    expect(RANDOM_POOL).not.toContain('none');
    // Every other name the server knows is in it (the pool is made from the generated list).
    expect([...RANDOM_POOL].sort()).toEqual(BACKGROUND_TRANSITIONS.filter((t) => t !== 'random' && t !== 'none').sort());
  });

  // Task 9.39 (A39-8): the hint says "Random uses a different effect each time".
  it('random never gives the effect it has just used, and may give every other', () => {
    for (const now of RANDOM_POOL) {
      const others = RANDOM_POOL.filter((t) => t !== now);
      const roll = vi.spyOn(Math, 'random');
      const given = RANDOM_POOL.map((_, i) => {
        roll.mockReturnValue(i / RANDOM_POOL.length);
        return randomTransition(now);
      });
      roll.mockRestore();
      expect(new Set(given), now).toEqual(new Set(others));
    }
  });
});
