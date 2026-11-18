// UI rulebook 4 (Hint), 19 (Field labels) and 61 (Text sizes), Task 74. Small text is one of two tokens
// (--font-small 0.875rem, --font-tiny 0.8125rem) and nothing smaller; a hint is app.css .hint (grey, small,
// never italic); a field label is app.css's label rule (bold, 1rem). No component keeps its own copy.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');
const files = (dir: string): string[] =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    if (f === 'node_modules') return [];
    return statSync(p).isDirectory() ? files(p) : p.endsWith('.svelte') ? [p] : [];
  });
const styleOf = (s: string) => (s.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
const rules = (css: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({ sel: m[1].trim().replace(/\s+/g, ' '), body: m[2] }));
const svelte = files(SRC).map((f) => ({ rel: relative(SRC, f), css: styleOf(readFileSync(f, 'utf8')) }));

// The navbar's own glyphs (the text-size A buttons) are drawn in px on purpose; PartyTime is art.
const PX_OK = new Set(['lib/components/Navbar.svelte']);
const ART = new Set(['lib/components/PartyTime.svelte']);

describe('textLookGuard: the two small-text tokens (rulebook 61)', () => {
  it('app.css defines --font-small, --font-tiny and --font-mono', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).toMatch(/--font-small: 0\.875rem;/);
    expect(app).toMatch(/--font-tiny: 0\.8125rem;/);
    expect(app).toMatch(/--font-mono: /);
  });

  it('no component sets a rem text size below 1rem other than through the tokens, nor a px size', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      if (ART.has(rel)) continue;
      for (const m of css.matchAll(/font-size:\s*([\d.]+)(rem|px)\b/g)) {
        if (m[2] === 'px' && PX_OK.has(rel)) continue;
        if (m[2] === 'px' || Number(m[1]) < 1) bad.push(`${rel}: font-size: ${m[1]}${m[2]}`);
      }
    }
    expect(bad).toEqual([]);
  });
});

describe('textLookGuard: one hint and one label look (rulebook 4, 19)', () => {
  it('no component sets the colour, size, style or opacity of a hint', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      for (const { sel, body } of rules(css)) {
        if (!sel.split(',').every((p) => /(^|[\s.])hint$/.test(p.trim()))) continue;
        if (/(^|[;\s])(color|font-size|font-style|opacity)\s*:/.test(body)) bad.push(`${rel}: ${sel}`);
      }
    }
    expect(bad).toEqual([]);
  });

  it('no component sets the size or weight of a field label', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      for (const { sel, body } of rules(css)) {
        const parts = sel.split(',').map((p) => p.trim().split(' ').pop() ?? '');
        if (!parts.every((p) => /^(label|legend)$|^\.label(-text)?$|^\.field-label$/.test(p))) continue;
        if (/(^|[;\s])(font-size|font-weight)\s*:/.test(body)) bad.push(`${rel}: ${sel}`);
      }
    }
    expect(bad).toEqual([]);
  });

  it('a hint is never hidden while its field shows an error (it stays under the error)', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).toMatch(/\.field-error:has\(\+ \.hint, \+ small\) \{\s*margin-bottom: var\(--space-2\);/);
  });
});
