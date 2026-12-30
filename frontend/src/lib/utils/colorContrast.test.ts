import { describe, it, expect } from 'vitest';
import { apcaContrast, autoTextFor, drawnColourFor, parseHex, ratio, textColourOn, MIN_TEXT_CONTRAST, contrastRatio } from './colorContrast';
import { deriveFolderColours } from '#lib/layout/folderColours.ts';

// Batch B 2 (Jonathan's option A): ONE Auto rule everywhere. Auto picks white or black by APCA (the
// larger |Lc|), and the DRAWN colour (never the stored one) is moved toward black (white text) or white
// (black text) in 1% steps, only as far as that text needs to reach 4.5:1 WCAG.
const PICKS_WHITE = ['#0ea5e9', '#3b82f6', '#6366f1', '#888888', '#8b5cf6', '#a855f7', '#d946ef', '#ec4899', '#ef4444', '#f43f5e', '#f97316', '#64748b', '#000000'];
const PICKS_BLACK = ['#06b6d4', '#10b981', '#14b8a6', '#22c55e', '#84cc16', '#eab308', '#f59e0b', '#ffffff'];
// The darkening each white-text colour needs to reach 4.5:1 (1% steps); every other palette colour is drawn unchanged.
const DARKEN: Record<string, number> = {
  '#8b5cf6': 4, '#6366f1': 1, '#3b82f6': 12, '#ef4444': 10, '#f43f5e': 11, '#ec4899': 13, '#888888': 13,
  '#d946ef': 14, '#a855f7': 8, '#f97316': 24, '#0ea5e9': 24
};
const hex = (c: number[]) => '#' + c.map((x) => Math.round(x).toString(16).padStart(2, '0')).join('');
const mixTo = (c: string, to: number, pct: number) => hex(parseHex(c)!.map((x) => x + (to - x) * (pct / 100)));
type Rgb = [number, number, number];
const WHITE: Rgb = [255, 255, 255];
const BLACK: Rgb = [0, 0, 0];

describe('APCA (0.0.98G-4g)', () => {
  it('reference values: black on white ~ 106.04, white on black ~ -107.88, a colour on itself 0', () => {
    expect(apcaContrast(BLACK, WHITE)).toBeCloseTo(106.04, 1);
    expect(apcaContrast(WHITE, BLACK)).toBeCloseTo(-107.88, 1);
    expect(apcaContrast([136, 136, 136], [136, 136, 136])).toBe(0);
  });
  it('reference pair: #888 text on #fff ~ 63.06; #fff text on #888 ~ -68.54', () => {
    expect(apcaContrast([136, 136, 136], WHITE)).toBeCloseTo(63.06, 1);
    expect(apcaContrast(WHITE, [136, 136, 136])).toBeCloseTo(-68.54, 1);
  });
});

describe('the one Auto rule: APCA picks, the drawn colour reaches 4.5:1', () => {
  it.each(PICKS_WHITE)('%s: Auto picks white, for a tile and a folder', (c) => {
    expect(autoTextFor(parseHex(c)!)).toBe('light');
    expect(textColourOn(c, 'auto').text).toBe('#ffffff');
    expect(textColourOn(c, undefined).text).toBe('#ffffff');
    expect(deriveFolderColours(c, 'auto').text).toBe('#ffffff');
    expect(deriveFolderColours(c).text).toBe('#ffffff');
  });
  it.each(PICKS_BLACK)('%s: Auto picks black, for a tile and a folder', (c) => {
    expect(autoTextFor(parseHex(c)!)).toBe('dark');
    expect(textColourOn(c, 'auto').text).toBe('#000000');
    expect(deriveFolderColours(c, 'auto').text).toBe('#000000');
  });
  it('the pick is the larger |Lc|, a tie going to white (every grey)', () => {
    for (let g = 0; g <= 255; g++) {
      const c: Rgb = [g, g, g];
      const w = Math.abs(apcaContrast(WHITE, c)), b = Math.abs(apcaContrast(BLACK, c));
      expect(autoTextFor(c), `grey ${g}`).toBe(w >= b ? 'light' : 'dark');
    }
  });

  it.each([...PICKS_WHITE, ...PICKS_BLACK])('%s: drawn darkened only as far as the text needs to reach 4.5:1', (c) => {
    const pct = DARKEN[c] ?? 0;
    const t = textColourOn(c, 'auto');
    const want = pct ? mixTo(c, 0, pct) : c;
    expect(t.fill, c).toBe(want);
    expect(t.adjusted, c).toBe(pct > 0);
    expect(t.contrast, c).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    expect(contrastRatio(t.text, want), c).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    // One step less would not reach it: never darker than needed.
    if (pct) expect(contrastRatio(t.text, mixTo(c, 0, pct - 1)), c).toBeLessThan(MIN_TEXT_CONTRAST);
    expect(t.contrastWarning).toBe(false);
    // A folder's base (what its panels derive from) is the same drawn colour.
    expect(deriveFolderColours(c, 'auto').base, c).toBe(want);
  });

  it('every grey: the drawn colour reaches 4.5:1, moving only away from the text (darker for white, lighter for black)', () => {
    let lightened = 0;
    for (let g = 0; g <= 255; g++) {
      const k: Rgb = [g, g, g];
      const pick = autoTextFor(k);
      const d = drawnColourFor(k, pick);
      expect(ratio(d, pick === 'light' ? WHITE : BLACK), `grey ${g}`).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
      if (pick === 'dark') {
        expect(d[0], `grey ${g}`).toBeGreaterThanOrEqual(g);
        if (d[0] > g) lightened++;
      } else expect(d[0], `grey ${g}`).toBeLessThanOrEqual(g);
    }
    // APCA never gives black where black falls below 4.5:1 (next test), so no grey is lightened.
    expect(lightened).toBe(0);
  });

  it("in practice only white text moves the colour: wherever APCA picks black, black already reaches 4.5:1", () => {
    for (let r = 0; r < 256; r += 5) for (let g = 0; g < 256; g += 5) for (let b = 0; b < 256; b += 5) {
      const c: Rgb = [r, g, b];
      if (autoTextFor(c) === 'dark') expect(ratio(c, BLACK), c.join(',')).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    }
  });

  it('drawnColourFor lightens toward white for black text when it has to (1% steps, no further than needed)', () => {
    const c: Rgb = [0x40, 0x40, 0x40];
    const d = drawnColourFor(c, 'dark');
    expect(ratio(d, BLACK)).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
    expect(d[0]).toBeGreaterThan(0x40);
    const step = (s: number) => c.map((x) => Math.round(x + (255 - x) * (s / 100))) as Rgb;
    let s = 0;
    while (ratio(step(s), BLACK) < MIN_TEXT_CONTRAST) s++;
    expect(d).toEqual(step(s));
    expect(s).toBeGreaterThan(0);
  });

  it("Light or Dark that matches Auto's pick looks exactly like Auto (same drawn colour, no warning)", () => {
    for (const c of PICKS_WHITE) {
      expect(textColourOn(c, 'light')).toEqual(textColourOn(c, 'auto'));
      expect(deriveFolderColours(c, 'light')).toEqual(deriveFolderColours(c, 'auto'));
    }
    for (const c of PICKS_BLACK) {
      expect(textColourOn(c, 'dark')).toEqual(textColourOn(c, 'auto'));
      expect(deriveFolderColours(c, 'dark')).toEqual(deriveFolderColours(c, 'auto'));
    }
  });

  it("a choice that differs from Auto's pick: the colour is drawn unchanged, warned only below 4.5:1", () => {
    expect(textColourOn('#8b5cf6', 'dark')).toMatchObject({ text: '#000000', fill: '#8b5cf6', adjusted: false, contrastWarning: false });
    expect(textColourOn('#f97316', 'dark')).toMatchObject({ fill: '#f97316', contrastWarning: false });
    expect(textColourOn('#3b82f6', 'dark').contrastWarning).toBe(false);
    const darkOnSlate = textColourOn('#64748b', 'dark'); // black ~4.4:1
    expect(darkOnSlate).toMatchObject({ fill: '#64748b', adjusted: false, contrastWarning: true });
    expect(darkOnSlate.contrast).toBeCloseTo(contrastRatio('#000000', '#64748b'), 5);
    expect(textColourOn('#f59e0b', 'light')).toMatchObject({ text: '#ffffff', fill: '#f59e0b', contrastWarning: true });
  });

  it('the stored alpha is kept on the drawn colour; a colour drawn unchanged is the stored value itself', () => {
    expect(textColourOn('#8b5cf680', 'auto').fill).toBe(mixTo('#8b5cf6', 0, 4) + '80');
    expect(textColourOn('#c5cf', 'auto').fill).toBe(hex(drawnColourFor([0xcc, 0x55, 0xcc], autoTextFor([0xcc, 0x55, 0xcc]))) + 'ff');
    expect(textColourOn('#22C55E', 'auto').fill).toBe('#22C55E');
    expect(textColourOn('#22c55e80', 'auto').fill).toBe('#22c55e80');
  });

  it('Auto always reaches the readable minimum on the colour it draws, and is never warned about', () => {
    for (let r = 0; r < 256; r += 17) for (let g = 0; g < 256; g += 17) for (let b = 0; b < 256; b += 17) {
      const c = hex([r, g, b]);
      const t = textColourOn(c, 'auto');
      expect(contrastRatio(t.text, t.fill!.slice(0, 7)), c).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
      expect(t.contrast, c).toBeGreaterThanOrEqual(MIN_TEXT_CONTRAST);
      expect(t.contrastWarning, c).toBe(false);
    }
  });
});

describe('textColourOn (a tile)', () => {
  it('an explicit Light or Dark choice wins', () => {
    expect(textColourOn('#22c55e', 'light').text).toBe('#ffffff');
    expect(textColourOn('#3b82f6', 'dark').text).toBe('#000000');
  });

  it('no colour: the theme text, whatever the choice', () => {
    for (const m of ['auto', 'light', 'dark', undefined]) {
      expect(textColourOn(undefined, m)).toMatchObject({ text: 'inherit', fill: null, themed: true, invalid: false, contrastWarning: false });
      expect(textColourOn('', m).text).toBe('inherit');
    }
  });

  it('a colour that cannot be read: the theme text, and says so', () => {
    for (const bad of ['not-a-color', '3b82f6', 'rgb(1,2,3)', '#12345', '#1234567']) {
      expect(textColourOn(bad, 'auto')).toMatchObject({ text: 'inherit', themed: true, invalid: true });
    }
  });
});

describe('parseHex', () => {
  it('reads the rgb part of #rgba and #rrggbbaa (alpha ignored): the auto text uses the rgb part', () => {
    expect(parseHex('#3b82f680')).toEqual([59, 130, 246]);
    expect(parseHex('#fff8')).toEqual([255, 255, 255]);
    expect(textColourOn('#3b82f680', 'auto')).toMatchObject({ text: '#ffffff', themed: false, invalid: false });
    expect(textColourOn('#0f172acc', 'auto').text).toBe('#ffffff');
  });

  it('reads #rgb and #rrggbb (what CSS draws)', () => {
    expect(parseHex('#fff')).toEqual([255, 255, 255]);
    expect(parseHex('#3B82F6')).toEqual([59, 130, 246]);
    expect(parseHex('3b82f6')).toBeNull();
    expect(parseHex(42)).toBeNull();
  });
});
