// Form-control guard (consistency audit F1, F2, F3, F5; Task 55). One field look: every text field
// and select has the global style (app.css: the theme's field background and max(16px, 1rem) text, so
// iOS never zooms and fields follow the text size); a component keeps only layout. One colour picker
// (the swatch ColorPicker), one on/off (a checkbox with the On/Off word), and one list of icon upload
// types. These grep the shipped source, so a local override can't come back unseen.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');

function shippedFiles(dir: string, ext: RegExp): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name === 'test') continue;
      out.push(...shippedFiles(p, ext));
    } else if (ext.test(name) && !/\.(test|spec)\.ts$/.test(name)) {
      out.push(p);
    }
  }
  return out;
}

const svelteFiles = shippedFiles(SRC, /\.svelte$/);
const rel = (p: string) => relative(SRC, p);

/** The classes put on a text field or select in a component's markup (not checkboxes, sliders…). */
function fieldClasses(markup: string): Set<string> {
  const out = new Set<string>();
  for (const m of markup.matchAll(/<(input|select|textarea)\b([^>]*?)>/g)) {
    const attrs = m[2];
    if (/type=["'](checkbox|radio|range|color|file|hidden)["']/.test(attrs)) continue;
    const c = attrs.match(/class=["']([^"'{]*)/);
    if (c) for (const x of c[1].split(/\s+/)) if (x) out.add(x);
    // class:name directives, and the plain words in a class={…} expression's strings.
    for (const d of attrs.matchAll(/class:([\w-]+)/g)) out.add(d[1]);
    const expr = attrs.match(/class=\{([^}]*)\}/);
    if (expr) for (const w of expr[1].matchAll(/['"`]([\w\s-]+)['"`]/g)) for (const x of w[1].split(/\s+/)) if (x) out.add(x);
  }
  return out;
}

describe('F1: text fields and selects have the one global look', () => {
  it('no component sets a field font size, font or background of its own', () => {
    const bad: string[] = [];
    for (const f of svelteFiles) {
      const src = readFileSync(f, 'utf8');
      const style = src.match(/<style[^>]*>([\s\S]*?)<\/style>/);
      if (!style) continue;
      const classes = fieldClasses(src.replace(/<style[\s\S]*?<\/style>/, ''));
      for (const m of style[1].matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
        const sel = m[1].replace(/\/\*[\s\S]*?\*\//g, '').trim();
        if (sel.startsWith('@') || /::?-webkit|::-moz|::-ms|::placeholder/.test(sel)) continue;
        const element = /(^|[\s,>+~(])(input|select|textarea)(?![\w-])(?!\[type=["']?(checkbox|radio|range|color|file))/.test(sel);
        const byClass = [...classes].some((c) => new RegExp(`\\.${c.replace(/-/g, '\\-')}(?![\\w-])`).test(sel));
        if (!element && !byClass) continue;
        for (const d of m[2].split(';')) {
          const [prop, ...v] = d.split(':');
          const p = prop?.trim();
          const val = v.join(':').trim();
          // A borderless field inside a search row may be see-through; a size may only grow (max(16px, …)).
          if (p === 'font-size' && !/^max\(16px/.test(val)) bad.push(`${rel(f)} [${sel}] font-size: ${val}`);
          if (p === 'font') bad.push(`${rel(f)} [${sel}] font: ${val}`);
          if ((p === 'background' || p === 'background-color') && !/^(transparent|none)$/.test(val))
            bad.push(`${rel(f)} [${sel}] ${p}: ${val}`);
          // The field's own text colour and focus ring are the global ones too. A see-through search
          // row (border: none) draws its focus on the row, so it may drop the field's outline.
          if (p === 'color' && !/^var\(--(bgsec-field-text|text-secondary)\)$/.test(val)) bad.push(`${rel(f)} [${sel}] color: ${val}`);
          if (p === 'outline' && /^none$/.test(val) && !/border:\s*none/.test(m[2])) bad.push(`${rel(f)} [${sel}] outline: none`);
        }
      }
    }
    expect(bad, 'use the global field look (app.css); keep only layout locally').toEqual([]);
  });

  it('the global field look keeps text at 16px or more, following the text size', () => {
    const css = readFileSync(join(SRC, 'app.css'), 'utf8');
    const rule = css.match(/\ninput,\s*textarea,\s*select\s*\{([^}]*)\}/);
    expect(rule).not.toBeNull();
    expect(rule![1]).toMatch(/font-size:\s*max\(16px,\s*1rem\)/);
    expect(rule![1]).toMatch(/background:\s*var\(--bg-secondary\)/);
  });
});

describe('F2: one colour picker', () => {
  it('a raw browser colour box appears only inside the shared ColorPicker', () => {
    const bad = svelteFiles
      .filter((f) => !f.endsWith('ColorPicker.svelte'))
      .filter((f) => /<input\b[^>]*type=["']color["']/.test(readFileSync(f, 'utf8')))
      .map(rel);
    expect(bad).toEqual([]);
  });
});

describe('F3: one on/off', () => {
  it('no toggle switch: every on/off is a checkbox with the On/Off word', () => {
    const bad = svelteFiles.filter((f) => /role=["']switch["']/.test(readFileSync(f, 'utf8'))).map(rel);
    expect(bad).toEqual([]);
  });
});

describe('F5: one list of icon upload types', () => {
  it('the types and their words come from ICON_UPLOAD_TYPES / ICON_UPLOAD_KINDS', () => {
    const files = shippedFiles(SRC, /\.(svelte|ts)$/).filter((f) => !f.endsWith('iconManage.ts'));
    const bad: string[] = [];
    for (const f of files) {
      const src = readFileSync(f, 'utf8');
      // The icon types are the ones with SVG (backgrounds take pictures only, a list of their own).
      if (/accept=["'][^"']*image\/svg\+xml/.test(src) || /\[[^\]]*'image\/png'[^\]]*'image\/svg\+xml'/.test(src)) bad.push(`${rel(f)}: its own type list`);
      if (/PNG, (SVG|JPG)/.test(src)) bad.push(`${rel(f)}: its own wording of the types`);
    }
    expect(bad).toEqual([]);
  });
});

// Task 74 (UI rulebook 21, 25, 28, 48; same-job audit D2, D3, D8, D9, D16): one control per kind of input.
describe('one control per kind of input', () => {
  const only = (pattern: RegExp, owners: string[]) =>
    svelteFiles.filter((f) => pattern.test(readFileSync(f, 'utf8'))).map(rel).filter((f) => !owners.includes(f)).sort();

  it('a number with a unit is the shared AmountField (no type="number" anywhere)', () => {
    expect(only(/type=["']number["']/, [])).toEqual([]);
  });

  it('a slider is SizeSlider (sizes) or OpacitySlider (opacities, and amounts on a scale)', () => {
    expect(only(/type=["']range["']/, ['lib/components/shared/SizeSlider.svelte', 'lib/components/admin/OpacitySlider.svelte'])).toEqual([]);
  });

  it('a search box is the shared SearchField', () => {
    expect(only(/type=["']search["']/, ['lib/components/shared/SearchField.svelte'])).toEqual([]);
  });

  // "Untick all (Esc)" is the editing bar's button that unticks the tiles, folders or tabs ticked on the dashboard
  // (Task 130, owner 2026-11-22: it was "Clear (Esc)"), not a list's tick-all: only that exact label is let through.
  it('ticking every row shown is the shared TickAll, never "Select all"', () => {
    const bad = svelteFiles
      .filter((f) => !f.endsWith('TickAll.svelte'))
      // The item menu's "Untick all", in its section for the ticked items beside a right-clicked item (Task 130), is the
      // same canvas untick as the bar's, not a list's tick-all: that one exact item is let through too.
      .filter((f) => /(>|')\s*(Tick all(?! likely)|Untick all(?! \(Esc\))|Select all|Select none)\b/.test(
        readFileSync(f, 'utf8').replace(f.endsWith('NodeContextMenu.svelte') ? "{ label: 'Untick all', icon: 'mdi:close'" : '\u0000', '')
      ))
      .map(rel);
    expect(bad).toEqual([]);
  });
});

// UI rulebook 52 (Task 74, audit D15): one progress bar, one upload counter.
describe('one progress', () => {
  it('a long job shows the shared ProgressBar (no <progress> or hand-made bar elsewhere)', () => {
    const bad = svelteFiles
      .filter((f) => !f.endsWith('ProgressBar.svelte'))
      .filter((f) => /<progress\b|class="bar-fill"/.test(readFileSync(f, 'utf8')))
      .map(rel);
    expect(bad).toEqual([]);
  });
  it('"Uploading i of n…" is written once (uploadingText)', () => {
    const bad = shippedFiles(SRC, /\.(svelte|ts)$/)
      .filter((f) => !f.endsWith('uploadResults.ts'))
      .filter((f) => /`Uploading \$\{/.test(readFileSync(f, 'utf8')))
      .map(rel);
    expect(bad).toEqual([]);
  });
});
