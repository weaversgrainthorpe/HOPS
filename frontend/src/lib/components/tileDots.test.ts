// A29-5 (R10, owner 2026-12-30): a tile's dot stands out from the disc it sits on, at least 3:1, in every theme
// preset, for every state it can show. A link tile's dot and a remote script tile's share one disc and one set of colours.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { THEME_PRESET_IDS, themeTokens, mixColours } from '#lib/stores/theme.ts';
import { contrastRatio, rgbHex, type Rgb } from '#lib/utils/colorContrast.ts';

const src = (rel: string) => readFileSync(join(resolve(process.cwd(), 'src'), rel), 'utf8');
const css = src('app.css').replace(/\/\*[\s\S]*?\*\//g, '');
const block = (from: string) => {
  const at = css.indexOf(from);
  expect(at, `${from} in app.css`).toBeGreaterThanOrEqual(0);
  return css.slice(at, css.indexOf('\n}', at));
};
const ROOT = block(':root {');
const LIGHT = block('[data-theme="light"] {');
/** A token as the mode draws it: the light theme's own value, or the shared one. */
function token(name: string, mode: 'light' | 'dark'): string {
  const of = (b: string) => new RegExp(`${name}:\\s*([^;]+);`).exec(b)?.[1].trim();
  const v = (mode === 'light' && of(LIGHT)) || of(ROOT);
  if (!v) throw new Error(`${name} is not in app.css`);
  return v;
}
/** #rrggbb or rgba(r, g, b, a), as its colour and its alpha. */
function read(v: string): { hex: string; alpha: number } {
  const m = /^rgba\((\d+), (\d+), (\d+), ([\d.]+)\)$/.exec(v);
  if (m) return { hex: rgbHex([+m[1], +m[2], +m[3]] as Rgb), alpha: Number(m[4]) };
  expect(v).toMatch(/^#[0-9a-f]{6}$/i);
  return { hex: v, alpha: 1 };
}
const over = (v: string, on: string) => mixColours(on, read(v).hex, read(v).alpha);

const DOTS = {
  Online: '--color-success',
  Offline: '--color-error',
  'Answering with an error': '--color-warning',
  'Checking, not checked': '--tile-dot-grey',
  "Out of date, can't reach HOPS": '--tile-dot-unsure'
} as const;

/** The owner's word is that dark themes stay exactly as they are; these 2 are the ones under 3:1 there. */
const DARK_AS_IS: Record<string, number> = { 'ocean / Checking, not checked': 2.6, 'forest / Checking, not checked': 2.5 };

describe("a tile's dot on its disc", () => {
  for (const mode of ['light', 'dark'] as const) {
    for (const id of THEME_PRESET_IDS) {
      it.each(Object.entries(DOTS))(`${id}, ${mode}: %s`, (state, name) => {
        const disc = over(token('--tile-dot-backdrop', mode), themeTokens(id, mode)!['--bg-secondary']);
        const least = (mode === 'dark' && DARK_AS_IS[`${id} / ${state}`]) || 3;
        expect(contrastRatio(over(token(name, mode), disc), disc)).toBeGreaterThanOrEqual(least);
      });
    }
  }
  it.each(Object.entries(DOTS))('a white tile in a light theme: %s', (_state, name) => {
    const disc = over(token('--tile-dot-backdrop', 'light'), '#ffffff');
    expect(contrastRatio(over(token(name, 'light'), disc), disc)).toBeGreaterThanOrEqual(3);
  });

  it('dark themes keep the disc and the greys they have', () => {
    expect(token('--tile-dot-backdrop', 'dark')).toBe('rgba(0, 0, 0, 0.4)');
    expect(token('--tile-dot-grey', 'dark')).toBe('#6b7280');
    expect(token('--tile-dot-unsure', 'dark')).toBe('rgba(148, 163, 184, 0.85)');
  });

  it.each(['StatusIndicator', 'ScriptComputerDot'])('%s draws its disc and greys from the tokens, with no colour of its own', (file) => {
    const s = src(`lib/components/${file}.svelte`);
    expect(s).toContain('background: var(--tile-dot-backdrop)');
    expect(s).toContain('color: var(--tile-dot-unsure)');
    expect(s.slice(s.indexOf('<style>'))).not.toMatch(/rgba?\(|#[0-9a-f]{3,8}\b/i);
  });
});
