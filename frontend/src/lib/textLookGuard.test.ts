// UI rulebook 4 (Hint), 19 (Field labels) and 61 (Text sizes), Task 74. Small text is one of two tokens
// (--font-small 0.875rem, --font-tiny 0.8125rem) and nothing smaller; a hint is app.css .hint (grey, small,
// never italic); a field label is app.css's label rule (bold, 1rem). No component keeps its own copy.
import { PHONE_QUERY, EDIT_QUERY } from '#lib/stores/phoneScreen.ts';
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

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
const svelteWithText = files(SRC).map((f) => {
  const text = readFileSync(f, 'utf8');
  return { rel: relative(SRC, f), css: styleOf(text), text: text.replace(/<style[\s\S]*?<\/style>/, '') };
});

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

  it('no component sets a text size below 1rem (rem, em or px) other than through the tokens', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      if (ART.has(rel)) continue;
      for (const m of css.matchAll(/font-size:\s*([\d.]+)(rem|em|px)\b/g)) {
        if (m[2] === 'px' && PX_OK.has(rel)) continue;
        if (m[2] === 'px' || Number(m[1]) < 1) bad.push(`${rel}: font-size: ${m[1]}${m[2]}`);
      }
    }
    expect(bad).toEqual([]);
  });

  // A size worked out from the screen (clamp, calc, min, max) is allowed only where the text scales with the
  // grid: a tile's name and badges and an open folder's bar, sized to their cells. PartyTime is art.
  const GRID_SCALED = new Set(['lib/components/layout/Folder.svelte', 'lib/components/layout/TileContent.svelte', 'lib/components/Entry.svelte']);
  it('no clamp() or calc() text size outside the grid-scaled folder bar', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      if (ART.has(rel) || GRID_SCALED.has(rel)) continue;
      for (const m of css.matchAll(/font-size:\s*(clamp|calc|min|max)\(/g)) bad.push(`${rel}: font-size: ${m[1]}(`);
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
    for (const { rel, css, text } of svelteWithText) {
      // Also the classes of whatever labels a control by id (aria-labelledby / labelledby), such as a tree's
      // "Destination": it is a field label too.
      const ids = new Set([...text.matchAll(/\blabelledby="([\w-]+)"/g)].map((m) => m[1]));
      const labelClasses = new Set<string>();
      // (Headings name a dialog or a section, not a control: they have their own look.)
      for (const m of text.matchAll(/<(?!h\d)\w+\b[^>]*?\bclass="([^"{]*)"[^>]*?\bid="([\w-]+)"/g)) if (ids.has(m[2])) m[1].split(/\s+/).forEach((c) => c && labelClasses.add(c));
      for (const m of text.matchAll(/<(?!h\d)\w+\b[^>]*?\bid="([\w-]+)"[^>]*?\bclass="([^"{]*)"/g)) if (ids.has(m[1])) m[2].split(/\s+/).forEach((c) => c && labelClasses.add(c));
      for (const { sel, body } of rules(css)) {
        const parts = sel.split(',').map((p) => p.trim().split(' ').pop() ?? '');
        if (!parts.every((p) => [...p.matchAll(/\.([\w-]+)/g)].some((m) => labelClasses.has(m[1])))) continue;
        if (parts.some((p) => /^\.(field-label|label-text|sub-title|section-title|part-title)$/.test(p))) continue;
        if (/(^|[;\s])(font-size|font-weight)\s*:/.test(body)) bad.push(`${rel}: ${sel} (labels a control)`);
      }
    }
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

// UI rulebook 2, 7, 34 (information is the theme's accent) and 60 (motion), Task 74.
describe('colours by meaning, and one motion rule', () => {
  const sources = files(SRC).map((f) => ({ rel: relative(SRC, f), text: readFileSync(f, 'utf8') }));

  it('no component colours by the fixed palette (COLORS.) or draws information in --info-solid', () => {
    const bad = sources.filter((f) => /\bCOLORS\./.test(f.text) || /--info-solid/.test(f.text)).map((f) => f.rel);
    expect(bad).toEqual([]);
  });

  it('every animation and transition obeys the Animations setting through app.css (no component tests reduced motion)', () => {
    const bad = sources.filter((f) => /@media[^{]*prefers-reduced-motion/.test(styleOf(f.text))).map((f) => f.rel);
    expect(bad).toEqual([]);
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app).toMatch(/:root\[data-motion="off"\] \*,/);
    expect(app).toMatch(/@media \(prefers-reduced-motion: reduce\) \{\s*:root:not\(\[data-motion="always"\]\) \*,/);
    expect(readFileSync(join(SRC, 'routes/+layout.svelte'), 'utf8')).toMatch(/document\.documentElement\.dataset\.motion = motionMode/);
  });
});

// UI rulebook 61 (Decision 17, owner ruling 2026-11-20 CA3-09): one phone width (480 px, the same as
// PHONE_QUERY, which decides "dashboards only") and one tablet width (1024 px); and (owner ruling 2026-11-21,
// Task 109) the editing width, 720 px (EDIT_QUERY is 719 px and narrower: no editing or Settings below it).
const WIDTHS = ['480', '719', '720', '1024'];
describe('screen widths', () => {
  // The navbar keeps its own fit-to-screen steps (fitBar) and the bar height that goes with them.
  const NAVBAR = new Set(['lib/components/Navbar.svelte']);
  // The note that explains the missing edit pencil shows at exactly the navbar's width for hiding it.
  const NAVBAR_TIED: Record<string, string> = { 'routes/settings/dashboards/+page.svelte': '480' };
  it('the phone width in CSS is the one PHONE_QUERY reads (480 px)', () => {
    expect(PHONE_QUERY).toBe('(max-width: 480px)');
  });
  it('the editing width is the one EDIT_QUERY reads (719 px and narrower: too narrow to edit)', () => {
    expect(EDIT_QUERY).toBe('(max-width: 719px)');
  });
  it('@media widths are only 480 px, 719/720 px and 1024 px (plus pointer and hover), outside the navbar', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      if (NAVBAR.has(rel)) continue;
      for (const m of css.matchAll(/@media[^{]*?(min|max)-width:\s*(\d+)px/g)) {
        if (WIDTHS.includes(m[2]) || NAVBAR_TIED[rel] === m[2]) continue;
        bad.push(`${rel}: ${m[0]}`);
      }
    }
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    const appWidths = [...app.matchAll(/@media[^{]*?(?:min|max)-width:\s*(\d+)px[^{]*\{\s*([^{]*)\{/g)]
      .filter((m) => !WIDTHS.includes(m[1]) && !(m[1] === '768' && /:root/.test(m[2])))
      .map((m) => `app.css: ${m[1]}px`);
    expect([...bad, ...appWidths]).toEqual([]);
  });
});

// UI rulebook 63 (Decision 18), Task 74: names in visible text are in straight double quotes.
describe('straight quotes', () => {
  it('no curly double quotes in shipped code (comments aside)', () => {
    const walk = (dir: string): string[] =>
      readdirSync(dir).flatMap((f) => {
        const p = join(dir, f);
        if (f === 'node_modules') return [];
        return statSync(p).isDirectory() ? walk(p) : /\.(svelte|ts)$/.test(f) && !/\.test\.ts$/.test(f) ? [p] : [];
      });
    const bad: string[] = [];
    for (const f of walk(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        if (/[“”]/.test(line) && !/^\s*(\/\/|\*|\/\*|<!--)/.test(line)) bad.push(`${relative(SRC, f)}:${i + 1}`);
      });
    }
    expect(bad).toEqual([]);
  });
});

// UI rulebook 9 (Task 74): one monospace token, used only for text typed or compared exactly.
describe('one monospace', () => {
  it('no font-family in components except inherit or var(--font-mono) (the navbar\'s serif text-size glyph aside)', () => {
    const bad: string[] = [];
    for (const { rel, css } of svelte) {
      for (const m of css.matchAll(/font-family:\s*([^;}]+)/g)) {
        const v = m[1].trim();
        if (v === 'inherit' || v === 'var(--font-mono)') continue;
        if (rel === 'lib/components/Navbar.svelte' && v === 'serif') continue;
        bad.push(`${rel}: ${v}`);
      }
    }
    expect(bad).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('textLookGuard', files(SRC), 100));
});
