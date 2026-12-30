import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';

// R10: the ring round whatever Tab has reached is seen on every theme. On sunset, ocean and forest --accent is a
// gradient, which is no colour, so an outline, a border or a box-shadow made of it isn't drawn. Every ring takes
// --accent-solid, a plain colour on every theme, at least 3:1 on the page and on a panel (stores/theme.test.ts).

const SRC = resolve(process.cwd(), 'src');

function styled(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) return styled(p);
    return /\.(svelte|css)$/.test(name) ? [p] : [];
  });
}

/** Each innermost CSS rule of a file: its selector and its declarations, comments left out. */
function rules(file: string, text: string): { selector: string; body: string }[] {
  const css = file.endsWith('.css') ? text : (/<style[^>]*>([\s\S]*?)<\/style>/.exec(text)?.[1] ?? '');
  return [...css.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/([^{};]*)\{([^{}]*)\}/g)].map((m) => ({
    selector: m[1].trim().replace(/\s+/g, ' '),
    body: m[2]
  }));
}

/**
 * A line drawn round (or beside) something with the accent that can be a gradient. As the fallback of --accent-solid,
 * which every theme sets, it is never used.
 */
const GRADIENT_LINE = /(?:^|[;\s])(?:outline|border|box-shadow)[a-z-]*:[^;]*(?<!--accent-solid,\s*)var\(--accent\s*[,)]/;
const isFocus = (selector: string) => /:focus/.test(selector);
const drawsALine = (body: string) => /(?:^|[;\s])(?:outline|border|box-shadow)[a-z-]*:/.test(body);

/** Marks that do a focus ring's job without :focus in their selector, and the 2 other lines of the same fault. */
const SAME_JOB: { file: string; selector: string }[] = [
  // The suggestion the arrow keys are on: the field keeps the focus, so this is what shows where you are.
  { file: 'lib/components/admin/IconEditModal.svelte', selector: '.suggestions li.active' },
  // The page arrow a drag is holding.
  { file: 'lib/components/layout/PageNav.svelte', selector: '.page-bar button.holding' },
  // The left edge of a group in the usage lists.
  { file: 'app.css', selector: '.report-group' }
];

describe('the keyboard focus ring is seen on every theme', () => {
  const files = styled(SRC).map((f) => ({ file: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));
  const all = files.flatMap(({ file, text }) => rules(file, text).map((r) => ({ file, ...r })));

  it('no focus ring is drawn with --accent, which is a gradient on 3 themes', () => {
    const rings = all.filter((r) => isFocus(r.selector) && drawsALine(r.body));
    // It read the screens: the app-wide rings and the components' own.
    expect(files.length).toBeGreaterThan(100);
    expect(rings.length).toBeGreaterThan(25);
    expect(rings.filter((r) => GRADIENT_LINE.test(r.body)).map((r) => `${r.file}: ${r.selector}`)).toEqual([]);
  });

  it.each(SAME_JOB)('nor is $selector ($file)', ({ file, selector }) => {
    const found = all.filter((r) => r.file === file && r.selector === selector);
    expect(found.length).toBeGreaterThan(0);
    expect(found.filter((r) => GRADIENT_LINE.test(r.body))).toEqual([]);
  });

  it('it finds a ring drawn with --accent when there is one, and not one that only falls back to it', () => {
    const [bad, fallback] = rules('x.css', '/* a */ .a:focus-visible { outline: 2px solid var(--accent); } .b:focus { outline: 2px solid var(--accent-solid, var(--accent)); }');
    expect(isFocus(bad.selector) && GRADIENT_LINE.test(bad.body)).toBe(true);
    expect(GRADIENT_LINE.test('box-shadow: 0 0 0 2px var(--bg-primary), 0 0 0 4px var(--accent)')).toBe(true);
    expect(isFocus(fallback.selector) && drawsALine(fallback.body)).toBe(true);
    expect(GRADIENT_LINE.test(fallback.body)).toBe(false);
  });
});
