import { describe, it, expect } from 'vitest';
import { presetUrl, PRESETS_VERSION } from './presetUrl';
import { cssUrl } from '$lib/components/background/backgroundUrl';

// Task 32 fix round 1 (I1): a preset's picture can change between releases (3.2: Orange glow, Raspberry
// Pi) while its stored URL stays the same, so every drawn preset carries this build's version.
describe('presetUrl', () => {
  it('adds the build version to a preset URL only', () => {
    expect(PRESETS_VERSION).toBe('testpresets');
    expect(presetUrl('/presets/orange-glow.jpg')).toBe('/presets/orange-glow.jpg?v=testpresets');
    expect(presetUrl('/presets/x.jpg?v=other')).toBe('/presets/x.jpg?v=other');
    for (const u of ['/backgrounds/up.png', 'https://example.com/presets/x.jpg', '', null, undefined]) expect(presetUrl(u)).toBe(u);
  });

  it('every background drawn through cssUrl gets it; other pictures are untouched', () => {
    expect(cssUrl('/presets/raspberry-pi.jpg')).toBe('url("/presets/raspberry-pi.jpg?v=testpresets")');
    expect(cssUrl('/backgrounds/a.jpg')).toBe('url("/backgrounds/a.jpg")');
  });
});
