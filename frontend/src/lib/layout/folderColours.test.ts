// One folder colour drives the look — back panel (and tab) darker, front
// lighter, a gradient and an outline — with contrast-safe text, and a visible warning when an
// explicit light/dark text choice fails 4.5:1 on the panels it sits on.
import { describe, it, expect } from 'vitest';
import { deriveFolderColours, contrastRatio, MIN_TEXT_CONTRAST } from './folderColours';
import { textColourOn } from '$lib/utils/colorContrast';
import { THEME_PRESET_IDS, TEXT_PRIMARY, themeTokens } from '$lib/stores/theme';

const lum = (hex: string) => {
  const n = parseInt(hex.slice(1), 16);
  const ch = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
};
const HEX = /^#[0-9a-f]{6}$/;

// A spread of real picker colours, dark through light, plus the hard middle greys.
const SAMPLES = [
  '#000000', '#ffffff', '#1e293b', '#0f172a', '#f8fafc', '#fde047', '#22c55e', '#3b82f6', '#ef4444',
  '#a855f7', '#f97316', '#14b8a6', '#777777', '#808080', '#888888', '#959595', '#6b7280', '#ec4899', '#84cc16'
];

describe('contrastRatio (WCAG 2)', () => {
  it('black on white is 21:1, a colour on itself 1:1', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 5);
    expect(contrastRatio('#3b82f6', '#3b82f6')).toBeCloseTo(1, 5);
  });
  it('the floor is 4.5:1', () => {
    expect(MIN_TEXT_CONTRAST).toBe(4.5);
  });
});

describe('deriveFolderColours', () => {
  it('the back panel (and tab) is darker than the drawn colour, the front lighter, the outline darkest', () => {
    for (const c of ['#3b82f6', '#22c55e', '#777777', '#ef4444']) {
      const f = deriveFolderColours(c, 'auto');
      expect(f.themed).toBe(false);
      for (const v of [f.base, f.back, f.front, f.outline, f.gradient.from, f.gradient.to]) expect(v).toMatch(HEX);
      expect(lum(f.back)).toBeLessThan(lum(f.base));
      // White text: the front lightens only as far as white stays readable — none, for a colour Auto
      // just darkened to reach 4.5:1 (#3b82f6, #ef4444); black text: always lighter.
      if (f.text === '#000000' || !f.adjusted) expect(lum(f.front)).toBeGreaterThan(lum(f.base));
      else expect(lum(f.front)).toBeGreaterThanOrEqual(lum(f.base));
      expect(lum(f.outline)).toBeLessThan(lum(f.back));
      // The gradient runs front → the colour itself (one gradient, Tenet 4).
      expect(f.gradient).toEqual({ from: f.front, to: f.base });
    }
  });

  it('auto text is contrast-safe (>= 4.5:1) on the back AND the front, for dark and light colours alike', () => {
    for (const c of SAMPLES) {
      const f = deriveFolderColours(c, 'auto');
      expect(f.text === '#ffffff' || f.text === '#000000', c).toBe(true);
      expect(contrastRatio(f.text, f.back), `${c} back`).toBeGreaterThanOrEqual(4.5);
      expect(contrastRatio(f.text, f.front), `${c} front`).toBeGreaterThanOrEqual(4.5);
      expect(contrastRatio(f.text, f.gradient.to), `${c} gradient`).toBeGreaterThanOrEqual(4.5);
      expect(f.contrastWarning, c).toBe(false);
    }
  });

  it('a missing textColor is auto', () => {
    expect(deriveFolderColours('#1e293b')).toEqual(deriveFolderColours('#1e293b', 'auto'));
  });

  it('dark colour: auto picks light text; light colour: auto picks dark text', () => {
    expect(deriveFolderColours('#0f172a', 'auto').text).toBe('#ffffff');
    expect(deriveFolderColours('#fde047', 'auto').text).toBe('#000000');
  });

  it('an explicit choice still wins — and warns when it fails 4.5:1', () => {
    const lightOnYellow = deriveFolderColours('#fde047', 'light');
    expect(lightOnYellow.text).toBe('#ffffff');
    expect(lightOnYellow.contrastWarning).toBe(true);
    expect(lightOnYellow.contrast).toBeLessThan(4.5);

    const darkOnNavy = deriveFolderColours('#0f172a', 'dark');
    expect(darkOnNavy.text).toBe('#000000');
    expect(darkOnNavy.contrastWarning).toBe(true);

    const lightOnNavy = deriveFolderColours('#0f172a', 'light');
    expect(lightOnNavy.contrastWarning).toBe(false);
    expect(lightOnNavy.contrast).toBeGreaterThanOrEqual(4.5);

    const darkOnYellow = deriveFolderColours('#fde047', 'dark');
    expect(darkOnYellow.contrastWarning).toBe(false);
  });

  // Batch B 2 (option A): Auto's pick draws the colour moved only as far as its text needs; a choice
  // that matches Auto's pick looks the same; one that differs draws the stored colour unchanged.
  it("Light matching Auto's pick shares Auto's drawn colour and panels; Dark (not Auto's pick) draws the stored colour", () => {
    const a = deriveFolderColours('#3b82f6', 'auto');
    const l = deriveFolderColours('#3b82f6', 'light');
    const d = deriveFolderColours('#3b82f6', 'dark');
    expect(a.text).toBe('#ffffff');
    expect(l).toEqual(a);
    expect(a.adjusted).toBe(true);
    expect(a.base).not.toBe('#3b82f6');
    expect(d.base).toBe('#3b82f6');
    expect(d.fill).toBe('#3b82f6');
    expect(d.adjusted).toBe(false);
    // Measured on the panels it sits on (the back is darker): warned exactly when below 4.5:1.
    expect(d.contrastWarning).toBe(d.contrast < MIN_TEXT_CONTRAST);
  });

  // Fix round 1 (I1): an explicit choice that is not Auto's pick shades the panels keeping THAT text
  // readable (as 3.1 kept Auto's), so a folder warns exactly when a tile in the same colour does.
  it.each(['#3b82f6', '#8b5cf6'])("Dark on %s (not Auto's pick): the panels keep black >= 4.5:1; no warning, as on a tile", (c) => {
    const f = deriveFolderColours(c, 'dark');
    const t = textColourOn(c, 'dark');
    expect(t.contrastWarning).toBe(false);
    expect(f.contrastWarning).toBe(t.contrastWarning);
    expect(f.contrast).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    expect(contrastRatio('#000000', f.back)).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    expect(contrastRatio('#000000', f.front)).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    // A darker back panel only as far as black allows; never above the tile's own contrast.
    expect(lum(f.back)).toBeLessThanOrEqual(lum(c));
    expect(f.contrast).toBeLessThanOrEqual(t.contrast);
  });
  it("a non-Auto pick that already fails on the colour warns on the folder as on the tile (and isn't shaded toward the text)", () => {
    for (const [c, m] of [['#64748b', 'dark'], ['#f59e0b', 'light'], ['#0f172a', 'dark'], ['#fde047', 'light']] as const) {
      const f = deriveFolderColours(c, m);
      const t = textColourOn(c, m);
      expect(t.contrastWarning, `${c} ${m}`).toBe(true);
      expect(f.contrastWarning, `${c} ${m}`).toBe(true);
      expect(f.contrast, `${c} ${m}`).toBeLessThanOrEqual(t.contrast + 1e-9);
    }
  });

  it('the Rounded fill is the drawn colour (stored alpha kept); unchanged colours are the stored value', () => {
    const a = deriveFolderColours('#8b5cf6', 'auto');
    expect(a.fill).toBe(a.base);
    expect(deriveFolderColours('#8b5cf680', 'auto').fill).toBe(a.base + '80');
    expect(deriveFolderColours('#22C55E', 'auto').fill).toBe('#22C55E');
    expect(deriveFolderColours('#22C55E', 'auto').base).toBe('#22c55e');
  });

  it('the see-through Outlined look draws its line from the stored colour (no text sits on it)', () => {
    const o = deriveFolderColours('#f97316', 'auto', null, true);
    expect(o.base).toBe('#f97316');
    expect(o.fill).toBe('#f97316');
    expect(o.adjusted).toBe(false);
  });

  it("an explicit choice that is not Auto's pick keeps the stored colour and shades for ITS text", () => {
    // Orange: Auto is white. Dark keeps the colour unchanged; the panels shade keeping black readable:
    // the front lightens (black gains), the back darkens only as far as black keeps 4.5:1.
    const d = deriveFolderColours('#f97316', 'dark');
    expect(d.base).toBe('#f97316');
    expect(lum(d.front)).toBeGreaterThan(lum('#f97316'));
    expect(lum(d.back)).toBeLessThan(lum('#f97316'));
    expect(contrastRatio('#000000', d.back)).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    expect(d.contrastWarning).toBe(false);
  });
  it('a text that already fails on the stored colour is not shaded toward (shadeKeeping returns the colour)', () => {
    // Slate with Dark: black is 4.4:1 on the colour itself, so the back can't darken at all.
    const d = deriveFolderColours('#64748b', 'dark');
    expect(d.back).toBe('#64748b');
    expect(d.contrastWarning).toBe(true);
  });

  it('accepts #rgb and any case; the base is normalised', () => {
    expect(deriveFolderColours('#ABC').base).toBe('#aabbcc');
    expect(deriveFolderColours('#22C55E').base).toBe('#22c55e');
  });

  it('no colour: the theme surface (CSS colours), no computed contrast and no warning', () => {
    for (const c of [undefined, '']) {
      const f = deriveFolderColours(c, 'auto');
      expect(f.themed).toBe(true);
      expect(f.invalid).toBe(false);
      expect(f.base).toBe('var(--bg-secondary)');
      expect(f.back).toContain('var(--bg-secondary)');
      expect(f.front).toContain('var(--bg-secondary)');
      expect(f.text).toBe('var(--text-primary)');
      expect(f.contrastWarning).toBe(false);
    }
  });

  it('no colour: an explicit Light or Dark is still used (white / black); Auto is the theme text', () => {
    for (const c of [undefined, '', 'not-a-colour']) {
      expect(deriveFolderColours(c, 'light').text, String(c)).toBe('#ffffff');
      expect(deriveFolderColours(c, 'dark').text, String(c)).toBe('#000000');
      // Batch B 1: the theme's text token, never 'inherit' (inside a coloured folder that inherited
      // the parent's black onto the dark theme surface: ~1.3:1).
      expect(deriveFolderColours(c, 'auto').text, String(c)).toBe('var(--text-primary)');
      expect(deriveFolderColours(c).text, String(c)).toBe('var(--text-primary)');
      // No fill colour to measure against: no contrast and no warning.
      expect(deriveFolderColours(c, 'light').contrastWarning).toBe(false);
    }
  });

  it('no colour: given the theme surface it draws on, an explicit Light / Dark is measured on that (back and front) and warned about', () => {
    // The light theme's surface (#f1f5f9): white text is unreadable on it, black is fine.
    const light = deriveFolderColours(undefined, 'light', '#f1f5f9');
    expect(light.themed).toBe(true);
    expect(light.contrast).toBeLessThan(MIN_TEXT_CONTRAST);
    expect(light.contrastWarning).toBe(true);
    expect(deriveFolderColours(undefined, 'dark', '#f1f5f9').contrastWarning).toBe(false);
    // The dark theme's (#1e293b): the other way round.
    expect(deriveFolderColours('', 'dark', '#1e293b').contrastWarning).toBe(true);
    expect(deriveFolderColours('', 'light', '#1e293b').contrastWarning).toBe(false);
    // Measured on the panels the theme draws (CSS color-mix): the back 18% toward black, the front 14% toward white.
    const back = '#' + [0x1e, 0x29, 0x3b].map((x) => Math.round(x * 0.82).toString(16).padStart(2, '0')).join('');
    const front = '#' + [0x1e, 0x29, 0x3b].map((x) => Math.round(x + (255 - x) * 0.14).toString(16).padStart(2, '0')).join('');
    expect(deriveFolderColours(undefined, 'dark', '#1e293b').contrast).toBeCloseTo(
      Math.min(contrastRatio('#000000', back), contrastRatio('#000000', front)), 5);
    // Auto never warns; the panels drawn are still the theme's CSS colours.
    expect(deriveFolderColours(undefined, 'auto', '#f1f5f9').contrastWarning).toBe(false);
    expect(light.base).toBe('var(--bg-secondary)');
  });

  it('no colour, Auto: --text-primary is readable (>= 4.5:1) on the theme panels of every preset, light and dark', () => {
    // The panels exactly as the CSS mixes them: back 18% toward black, front 14% toward white.
    const mixHex = (hex: string, to: number, t: number) =>
      '#' + [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).map((x) => Math.round(x + (to - x) * t).toString(16).padStart(2, '0')).join('');
    for (const id of THEME_PRESET_IDS) {
      for (const mode of ['light', 'dark'] as const) {
        const surface = themeTokens(id, mode)!['--bg-secondary'];
        const text = TEXT_PRIMARY[mode];
        for (const panel of [surface, mixHex(surface, 0, 0.18), mixHex(surface, 255, 0.14)]) {
          expect(contrastRatio(text, panel), `${id} ${mode} ${panel}`).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
        }
      }
    }
  });

  it('no colour and a theme surface that cannot be read (or is see-through): no contrast, no warning (never a guess)', () => {
    for (const surface of [null, undefined, '', 'rgb(1 2 3)', 'var(--x)', '#f1f5f980']) {
      const f = deriveFolderColours(undefined, 'light', surface);
      expect(Number.isNaN(f.contrast), String(surface)).toBe(true);
      expect(f.contrastWarning, String(surface)).toBe(false);
    }
  });

  it('an unreadable colour is NOT silent: it draws as the theme and says so (invalid: true)', () => {
    for (const c of ['red', 'rgb(1,2,3)', '#12345', 'url(x)', '#zzzzzz']) {
      const f = deriveFolderColours(c, 'auto');
      expect(f.themed, c).toBe(true);
      expect(f.invalid, c).toBe(true);
      expect(f.base).toBe('var(--bg-secondary)');
    }
  });
});

describe('colourBackgroundText (Task 143)', () => {
  it('a folder with no colour of its own and a colour background: THE one rule on that colour', async () => {
    const { colourBackgroundText } = await import('./folderColours');
    const { textColourOn } = await import('../utils/colorContrast');
    const bg = { type: 'color', value: '#1e3a8a' };
    expect(colourBackgroundText(undefined, undefined, bg)).toBe(textColourOn('#1e3a8a').text);
    expect(colourBackgroundText(undefined, 'dark', bg)).toBe(textColourOn('#1e3a8a', 'dark').text);
    expect(colourBackgroundText(null, 'auto', { type: 'color', value: '#fef3c7' })).toBe(textColourOn('#fef3c7').text);
  });
  it('not when the folder has its own colour, the background is a picture, inherited, or unreadable', async () => {
    const { colourBackgroundText } = await import('./folderColours');
    expect(colourBackgroundText('#ff0000', undefined, { type: 'color', value: '#1e3a8a' })).toBeUndefined();
    expect(colourBackgroundText(undefined, undefined, { type: 'image', value: '/x.jpg' })).toBeUndefined();
    expect(colourBackgroundText(undefined, undefined, { type: 'color', value: '#1e3a8a', inherit: true })).toBeUndefined();
    expect(colourBackgroundText(undefined, undefined, { type: 'color', value: 'nope' })).toBeUndefined();
    expect(colourBackgroundText(undefined, undefined, null)).toBeUndefined();
  });
});

