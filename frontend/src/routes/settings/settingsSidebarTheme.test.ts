import { describe, it, expect } from 'vitest';
import { THEME_PRESET_IDS, themeTokens, contrastRatio, TEXT_PRIMARY } from '#lib/stores/theme.ts';

// Owner (Task 30 fix round 1): the Settings sidebar follows the theme. Its colours are the theme's
// tokens (routes/settings/+layout.svelte), so the contrast it needs holds in every preset and mode.
describe('Settings sidebar colours in every theme', () => {
  for (const id of THEME_PRESET_IDS) {
    for (const mode of ['light', 'dark'] as const) {
      it(`${id} ${mode}`, () => {
        const t = themeTokens(id, mode)!;
        const text = TEXT_PRIMARY[mode];
        expect(contrastRatio(text, t['--bg-secondary']), 'item text on the menu').toBeGreaterThanOrEqual(4.5);
        expect(contrastRatio(text, t['--bg-tertiary']), 'hovered item text').toBeGreaterThanOrEqual(4.5);
        expect(contrastRatio(t['--on-accent'], t['--accent-solid']), 'current item text').toBeGreaterThanOrEqual(4.5);
        expect(contrastRatio(t['--accent-solid'], t['--bg-secondary']), 'current item against the menu').toBeGreaterThanOrEqual(3);
      });
    }
  }
});
