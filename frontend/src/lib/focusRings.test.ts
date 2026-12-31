import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';

// R10: the ring round whatever Tab has reached is seen on every theme. On sunset, ocean and forest --accent is a
// gradient, which is no colour, so an outline, a border or a box-shadow made of it isn't drawn. Every ring takes
// --accent-solid, a plain colour on every theme, at least 3:1 on the page and on a panel (stores/theme.test.ts).
// So does every other line: the border of what is chosen, held or pointed at would otherwise fall back to the text's
// colour, and a box-shadow to nothing. (A fill can be a gradient: background: var(--accent) is drawn.)

const SRC = resolve(process.cwd(), 'src');

function styled(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) return styled(p);
    return /\.(svelte|css|ts)$/.test(name) && !name.endsWith('.test.ts') ? [p] : [];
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
const GRADIENT_LINE = /(?:^|[;\s'"`])(?:outline|border|box-shadow|accent-color)[a-z-]*:[^;]*(?<!--accent-solid,\s*)var\(--accent(?:-hover)?\s*[,)]/;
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

/** What marks the one chosen, current, held or changed: each is a line, in --accent-solid. */
const CHOSEN: [file: string, selector: string][] = [
  ['lib/components/admin/ThemePickerModal.svelte', '.mode-card.selected'],
  ['lib/components/admin/ThemePickerModal.svelte', '.preset-card.selected'],
  ['lib/components/admin/ColorPicker.svelte', '.color-swatch.selected'],
  ['lib/components/admin/ColorPicker.svelte', '.color-swatch.none.selected, .color-swatch.bordered.selected'],
  ['lib/components/admin/ColorPicker.svelte', '.custom-picker-swatch.selected'],
  ['lib/components/admin/EntryEditModal.svelte', '.shape-choice.chosen'],
  ['lib/components/editor/FolderEditModal.svelte', '.shape-choice.chosen'],
  ['lib/components/editor/DashboardEditModal.svelte', '.tabs button.active'],
  ['lib/components/editor/DashboardEditModal.svelte', "[role='tabpanel'] :global(.row.asked-for)"],
  ['lib/components/shared/SettingRow.svelte', '.row.dirty'],
  ['lib/editor/drag/DragBreadcrumb.svelte', '.crumb.holding'],
  ['lib/components/admin/ImportModal.svelte', '.row-choice input[type="radio"]'],
  ['routes/settings/discovery/new/+page.svelte', '.intensity-card.active']
];

/** Rings drawn inside a row that has a fill of its own, where --accent-solid is lost: each takes a colour seen on it. */
const ON_A_FILL: [file: string, selector: string, colour: string][] = [
  // The chosen row's fill is --accent-solid itself: the ring is the colour of its text.
  ['lib/components/editor/DestinationTree.svelte', '.row.sel:focus-visible', '--on-accent'],
  // A raised row (--bg-tertiary): --accent-solid is under 3:1 on it in Default dark and Forest dark.
  ['lib/components/admin/IconEditModal.svelte', '.suggestions li.active', '--text-primary'],
  ['lib/components/editor/NodeContextMenu.svelte', '.item:focus-visible', '--text-primary'],
  ['lib/components/editor/SelectionBar.svelte', '.mi:focus-visible', '--text-primary'],
  ['routes/settings/helpers/+page.svelte', '.menu button:focus-visible', '--text-primary']
];

describe('the keyboard focus ring is seen on every theme', () => {
  const files = styled(SRC).map((f) => ({ file: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));
  const all = files.filter(({ file }) => !file.endsWith('.ts')).flatMap(({ file, text }) => rules(file, text).map((r) => ({ file, ...r })));

  it('no focus ring is drawn with --accent, which is a gradient on 3 themes', () => {
    const rings = all.filter((r) => isFocus(r.selector) && drawsALine(r.body));
    // It read the screens: the app-wide rings and the components' own.
    expect(files.filter(({ file }) => !file.endsWith('.ts')).length).toBeGreaterThan(100);
    expect(rings.length).toBeGreaterThan(25);
    expect(rings.filter((r) => GRADIENT_LINE.test(r.body)).map((r) => `${r.file}: ${r.selector}`)).toEqual([]);
  });

  it.each(SAME_JOB)('nor is $selector ($file)', ({ file, selector }) => {
    const found = all.filter((r) => r.file === file && r.selector === selector);
    expect(found.length).toBeGreaterThan(0);
    expect(found.filter((r) => GRADIENT_LINE.test(r.body))).toEqual([]);
  });

  it.each(ON_A_FILL)('%s: %s has its ring in %s', (file, selector, colour) => {
    const found = all.filter((r) => r.file === file && r.selector === selector && drawsALine(r.body));
    expect(found.length).toBeGreaterThan(0);
    for (const r of found) expect(r.body).toMatch(new RegExp(`(?:outline|box-shadow)[a-z-]*:[^;]*var\\(${colour}\\)`));
  });

  it.each(CHOSEN)('%s: %s is marked with a line in --accent-solid', (file, selector) => {
    const found = all.filter((r) => r.file === file && r.selector === selector);
    expect(found.length).toBeGreaterThan(0);
    expect(found.some((r) => /(?:outline|border|box-shadow|accent-color)[a-z-]*:[^;]*var\(--accent-solid\)/.test(r.body))).toBe(true);
  });

  it('no other line is drawn with --accent either, in a style or in the code', () => {
    expect(all.filter((r) => GRADIENT_LINE.test(r.body)).map((r) => `${r.file}: ${r.selector}`)).toEqual([]);
    const code = files.flatMap(({ file, text }) =>
      file.endsWith('.css') ? [] : text.replace(/<style[^>]*>[\s\S]*?<\/style>/, '').split('\n').filter((l) => GRADIENT_LINE.test(l)).map((l) => `${file}: ${l.trim()}`)
    );
    expect(code).toEqual([]);
  });

  it('it finds a ring drawn with --accent when there is one, and not one that only falls back to it', () => {
    const [bad, fallback] = rules('x.css', '/* a */ .a:focus-visible { outline: 2px solid var(--accent); } .b:focus { outline: 2px solid var(--accent-solid, var(--accent)); }');
    expect(isFocus(bad.selector) && GRADIENT_LINE.test(bad.body)).toBe(true);
    expect(GRADIENT_LINE.test('box-shadow: 0 0 0 2px var(--bg-primary), 0 0 0 4px var(--accent)')).toBe(true);
    expect(isFocus(fallback.selector) && drawsALine(fallback.body)).toBe(true);
    expect(GRADIENT_LINE.test(fallback.body)).toBe(false);
    for (const line of ['border-color: var(--accent)', 'border-color: var(--accent-hover)', 'accent-color: var(--accent)', 'border-color: var(--accent, var(--accent))', "'border:2px solid var(--accent)',"]) {
      expect(GRADIENT_LINE.test(line), line).toBe(true);
    }
    for (const line of ['background: var(--accent)', 'border-color: var(--accent-solid)', 'border-color: var(--accent-solid-hover)', 'border-color: var(--accent-text)']) {
      expect(GRADIENT_LINE.test(line), line).toBe(false);
    }
  });
});
