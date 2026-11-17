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

const WORDS = 'Save|Cancel|Close|Delete|Edit…?|Retry|Try again|Reload|Done|OK|Copy|Add';
// Attributes: anything but > and {, or a {…} value (which may hold => and >).
const ATTRS = '(?:[^>{]|\\{[^}]*\\})*';
const RAW_BUTTON = new RegExp(`<(button|Button)\\b${ATTRS}>\\s*(?:<Icon${ATTRS}/>\\s*)?(${WORDS})\\s*</(button|Button)>`, 'g');
// A letter then three dots, not a spread ({...rest} always has a brace or comma before the dots).
const THREE_DOTS = /[A-Za-z]\.\.\.(?![A-Za-z_$({[])/;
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
});
