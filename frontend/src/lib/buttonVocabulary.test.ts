// Button vocabulary guard (consistency audit B1, B4, B6, B7; Task 51). The shared actions (Save, Cancel,
// Close, Delete, Edit…, Retry, Add, Copy…) are drawn by ActionButton from shared/actions.ts, so each has
// one icon, word and look everywhere. This stops the look-alikes coming back:
//   (1) a raw <button> or <Button> whose whole visible text is one of those words (or a retired
//       variant: "Try again", "Reload", "Done", "OK"), optionally after an <Icon/>. It is matched
//       against the whole file, so a label on its own line and attributes holding arrow functions
//       (onclick={() => …}) are both seen;
//   (2) a busy or loading label written with three dots ("Saving...") instead of "…";
//   (3) a page or component redefining the shared icon-only button (.btn-icon) or the old local
//       look-alikes (.action, .retry-btn) in its own <style>.
// Limitation of (1): attribute values may hold one level of braces ({…}); a value with nested braces
// ({fn({ a: 1 })}) ends the match early, so that button is not checked.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function svelteFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...svelteFiles(p));
    else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

const WORDS = 'Save|Cancel|Close|Delete|Clear|Edit…?|Retry|Try again|Reload|Done|OK|Copy|Add|Dismiss|Restore|Rename…?|Export|Locate|Open address';
// Attributes: anything but > and {, or a {…} value (which may hold => and >).
const ATTRS = '(?:[^>{]|\\{[^}]*\\})*';
const RAW_BUTTON = new RegExp(`<(button|Button)\\b${ATTRS}>\\s*(?:<Icon${ATTRS}/>\\s*)?(${WORDS})\\s*</(button|Button)>`, 'g');
// A letter then three dots, not a spread ({...rest} always has a brace or comma before the dots).
const THREE_DOTS = /[A-Za-z]\.\.\.(?![A-Za-z_$({[])/;
// File choosers that are not an upload of a picture or a backup: imports read a file in the browser
// (dashboards, a restore of settings), so they keep their own Import button.
const KNOWN_FILE_INPUTS: string[] = []; // Task 74 (D11): the import choosers are UploadButton too.
// Where a spinner inside a button is not a button's busy mark, or is the button itself: Button and
// ActionButton; a tile's running badge (Entry); the navbar's large edit pencil (its own size); the edit
// toolbar's Save, whose two labels share one cell so the toolbar never moves.
const SPINNER_OWNERS = new Set([
  'lib/components/shared/Button.svelte',
  'lib/components/shared/ActionButton.svelte',
  'lib/components/Entry.svelte',
  'lib/components/Navbar.svelte',
  'lib/components/editor/EditToolbar.svelte'
]);
const LOCAL_LOOKALIKE = /^\s*\.(btn-icon|action|retry-btn)\s*[{,:]/;

describe('button vocabulary', () => {
  const files = svelteFiles(SRC).map((f) => ({ rel: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));

  it('sees a label on its own line, an <Icon/> before it, and arrow functions in attributes', () => {
    const sample = `<button type="button" class="btn-secondary" disabled={a > b} onclick={() => go('copy')}>
        <Icon icon="mdi:content-copy" width="18" />Copy
      </button>
      <Button variant="secondary" icon="mdi:plus" onclick={() => addCidr(s)}>
        Add
      </Button>
      <button onclick={() => x()}>Copy the details</button>`;
    expect([...sample.matchAll(RAW_BUTTON)].map((m) => m[2])).toEqual(['Copy', 'Add']);
  });

  it('the shared action words are drawn by ActionButton, not a raw button', () => {
    const bad: string[] = [];
    for (const { rel, text } of files) {
      for (const m of text.matchAll(RAW_BUTTON)) bad.push(`${rel}:${text.slice(0, m.index).split('\n').length} "${m[2]}"`);
    }
    expect(bad).toEqual([]);
  });

  it('busy and loading words end with "…", never "..."', () => {
    const bad: string[] = [];
    for (const { rel, text } of files) {
      text.split('\n').forEach((line, i) => {
        const t = line.trim();
        if (t.startsWith('//') || t.startsWith('*') || t.startsWith('<!--')) return;
        if (THREE_DOTS.test(line)) bad.push(`${rel}:${i + 1} ${t}`);
      });
    }
    expect(bad).toEqual([]);
  });

  it('no page redefines the shared icon-only button or the old look-alikes', () => {
    const bad: string[] = [];
    for (const { rel, text } of files) {
      const style = text.indexOf('<style');
      if (style < 0) continue;
      const before = text.slice(0, style).split('\n').length;
      text.slice(style).split('\n').forEach((line, i) => {
        if (LOCAL_LOOKALIKE.test(line)) bad.push(`${rel}:${before + i} ${line.trim()}`);
      });
    }
    expect(bad).toEqual([]);
  });

  // Task 68 (X1, B1): a button's spinner is Button `loading` or ActionButton `busy`, never drawn by hand,
  // and every upload is the shared UploadButton.
  it('no button draws its own mdi:loading spinner', () => {
    const bad: string[] = [];
    const SPIN_IN_BUTTON = new RegExp(`<button\\b${ATTRS}>(?:(?!</button>)[\\s\\S])*?mdi:loading`, 'g');
    for (const { rel, text } of files) {
      if (SPINNER_OWNERS.has(rel)) continue;
      for (const m of text.matchAll(SPIN_IN_BUTTON)) bad.push(`${rel}:${text.slice(0, m.index).split('\n').length}`);
    }
    expect(bad).toEqual([]);
  });

  it('every file chooser is the shared UploadButton (no <input type="file"> of its own)', () => {
    const own = files
      .filter((f) => f.rel !== 'lib/components/shared/UploadButton.svelte')
      .filter((f) => /<input\b[^>]*type="file"/.test(f.text))
      .map((f) => f.rel)
      .sort();
    expect(own).toEqual(KNOWN_FILE_INPUTS);
  });

  // UI rulebook 15 (Decision 10): "ghost" is retired, and Button draws app.css's .btn-* classes with no
  // copy of its own.
  it('no ghost buttons, and Button keeps no copy of the .btn-* look', () => {
    const ghosts = files.filter((f) => /variant=["']ghost["']/.test(f.text)).map((f) => f.rel);
    expect(ghosts).toEqual([]);
    const button = files.find((f) => f.rel === 'lib/components/shared/Button.svelte')!.text;
    expect(button).not.toMatch(/\.btn-(primary|secondary|danger|warning|ghost|success)\b[^{]*\{/);
    expect(button).not.toMatch(/'ghost'/);
  });

  // UI rulebook 15 (Decision 10, Task 74 fix round 2): every button is the shared Button or ActionButton.
  // A raw <button> that draws a button kind itself (class="btn-…", class:btn-…, or one built in class={…})
  // fails here. Button and ActionButton are the two that may.
  // Any btn-<word> class on a raw <button> (a kind, a size, btn-icon, or one not yet invented).
  const rawButtonsDrawingAKind = (markup: string): number[] => {
    const lines: number[] = [];
    for (const m of markup.matchAll(new RegExp(`<button\\b(${ATTRS})>`, 'g'))) {
      if (/(^|[\s"'`{:])btn-(\w|\$\{)/.test(m[1])) lines.push(markup.slice(0, m.index).split('\n').length);
    }
    return lines;
  };

  it('the raw-button check catches a raw button with any btn- class (self-test)', () => {
    expect(rawButtonsDrawingAKind('<button type="button" class="btn-secondary btn-sm" onclick={go}>Go</button>')).toEqual([1]);
    expect(rawButtonsDrawingAKind('<p>x</p>\n<button class="x btn-success">Done</button>')).toEqual([2]);
    expect(rawButtonsDrawingAKind('<button class:btn-danger={bad} onclick={() => go(1)}>Go</button>')).toEqual([1]);
    expect(rawButtonsDrawingAKind("<button class={`btn-${kind}`}>Go</button>")).toEqual([1]);
    expect(rawButtonsDrawingAKind('<button class="chip" onclick={go}>Go</button>')).toEqual([]);
    expect(rawButtonsDrawingAKind('<Button variant="secondary">Go</Button>')).toEqual([]);
  });

  it('no raw <button> draws a button kind: Button or ActionButton only', () => {
    const OWNERS = new Set(['lib/components/shared/Button.svelte', 'lib/components/shared/ActionButton.svelte']);
    const bad: string[] = [];
    for (const { rel, text } of files) {
      if (OWNERS.has(rel)) continue;
      const markup = text.replace(/<style[\s\S]*?<\/style>/, '');
      for (const line of rawButtonsDrawingAKind(markup)) bad.push(`${rel}:${line}`);
    }
    expect(bad).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('buttonVocabulary', svelteFiles(SRC), 100));
});
