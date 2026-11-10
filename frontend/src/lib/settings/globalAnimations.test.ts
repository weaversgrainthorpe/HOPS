import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';

// The global Animations setting for pages outside a dashboard: read from HOPS's settings; unknown
// (not loaded, or the load failed) means no motion.
const listSettings = vi.hoisted(() => vi.fn());
vi.mock('$lib/utils/api', () => ({ listSettings }));

import { globalAnimations, loadGlobalAnimations, animationsValue } from './globalAnimations';
import { animationsAllowed, GLOBAL_ANIMATIONS, setAnimationEnv, resetDropAnimationForTests } from '$lib/editor/drag/dropAnimation';

let reduced = false;
beforeEach(() => {
  resetDropAnimationForTests();
  setAnimationEnv({ reducedMotion: () => reduced });
  reduced = false;
  globalAnimations.set(null);
  listSettings.mockReset();
});

describe('globalAnimations', () => {
  it('loads display.animations from the settings, and the global scope follows it', async () => {
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(false); // not known yet: no motion
    listSettings.mockResolvedValue({ settings: [{ key: 'log.level', value: 'info' }, { key: 'display.animations', value: 'on' }] });
    await loadGlobalAnimations();
    expect(get(globalAnimations)).toBe('on');
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(true);
    reduced = true;
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(false);
    globalAnimations.set('always');
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(true);
    globalAnimations.set('off');
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(false);
  });

  it('a failed load or an unknown value leaves it unknown (no motion)', async () => {
    listSettings.mockRejectedValue(new Error('offline'));
    await loadGlobalAnimations();
    expect(get(globalAnimations)).toBeNull();
    listSettings.mockResolvedValue({ settings: [{ key: 'display.animations', value: 'sometimes' }] });
    await loadGlobalAnimations();
    expect(get(globalAnimations)).toBeNull();
    expect(animationsAllowed(GLOBAL_ANIMATIONS)).toBe(false);
    expect(animationsValue('always')).toBe('always');
  });
});
