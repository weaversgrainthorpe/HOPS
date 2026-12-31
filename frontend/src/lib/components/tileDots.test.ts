// A29-5, R29-4 (R10, owner 2026-12-30): a tile's dot stands out from the disc it sits on, at least 3:1, in every theme
// preset, light and dark, and on a tile of any colour, for every state it can show. A link tile's dot and a remote script tile's share one disc and one set of colours.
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

/** Colours an admin may give a tile, the lightest (white) first: the lighter the tile, the lighter the disc over it. */
const TILE_COLOURS = ['#ffffff', '#fde68a', '#f59e0b', '#22c55e', '#3b82f6'];

describe("a tile's dot on its disc", () => {
  for (const mode of ['light', 'dark'] as const) {
    const tiles = [
      ...THEME_PRESET_IDS.map((id) => [`${id}'s own tile`, themeTokens(id, mode)!['--bg-secondary']] as const),
      ...TILE_COLOURS.map((c) => [`a ${c} tile`, c] as const)
    ];
    for (const [tile, colour] of tiles) {
      it.each(Object.entries(DOTS))(`${mode} theme, ${tile}: %s`, (_state, name) => {
        const disc = over(token('--tile-dot-backdrop', mode), colour);
        expect(contrastRatio(over(token(name, mode), disc), disc)).toBeGreaterThanOrEqual(3);
      });
    }
  }

  it('light and dark themes share one disc and one set of greys, written once', () => {
    for (const name of ['--tile-dot-backdrop', '--tile-dot-grey', '--tile-dot-unsure']) {
      expect(css.split(`${name}:`).length - 1, name).toBe(1);
      expect(ROOT).toContain(`${name}:`);
    }
  });

  it.each(['StatusIndicator', 'ScriptComputerDot'])('%s draws its disc and greys from the tokens, with no colour of its own', (file) => {
    const s = src(`lib/components/${file}.svelte`);
    expect(s).toContain('background: var(--tile-dot-backdrop)');
    expect(s).toContain('color: var(--tile-dot-unsure)');
    expect(s.slice(s.indexOf('<style>'))).not.toMatch(/rgba?\(|#[0-9a-f]{3,8}\b/i);
  });
});
