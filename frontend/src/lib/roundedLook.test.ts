// Task 134 (tenet 12): a note's default look and a folder's Rounded look are one look with one name. The
// note's stored value stays `plain` (no migration); the user only ever sees "Rounded", and both boxes take
// their corner from ONE token, --rounded-radius, so they can't drift apart again.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const REPO = resolve(process.cwd(), '..');
const read = (p: string) => readFileSync(join(SRC, p), 'utf8');

/** The body of the first CSS rule whose selector list is exactly `selector`. */
function rule(css: string, selector: string): string {
  const at = css.indexOf(`\n  ${selector} {\n`);
  expect(at, `${selector} rule`).toBeGreaterThan(-1);
  const start = css.indexOf('{', at) + 1;
  return css.slice(start, css.indexOf('}', start));
}

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name === 'test' || name === 'node_modules') continue;
      out.push(...shippedFiles(p));
    } else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) {
      out.push(p);
    }
  }
  return out;
}

describe('the Rounded look (Task 134)', () => {
  it('one token: app.css defines --rounded-radius once, and the folder, the note and both previews use it', () => {
    const app = read('app.css');
    expect(app.match(/--rounded-radius:/g)).toHaveLength(1);
    expect(rule(read('lib/components/layout/Folder.svelte'), '.folder')).toMatch(/border: 1px solid var\(--border\);\s*border-radius: var\(--rounded-radius\);/);
    const entry = read('lib/components/Entry.svelte');
    expect(rule(entry, '.entry-note:not(.shaped-note)')).toMatch(/border-radius: var\(--rounded-radius\);/);
    // The note keeps the folder's edge, coloured or not, hovered or not (the folder's never changes).
    expect(entry).toMatch(/\.entry\.custom-color\.entry-note:not\(\.shaped-note\):not\(\.selected\):hover \{\s*border-color: var\(--border\);/);
    expect(rule(read('lib/components/editor/LookPreview.svelte'), '.look-shape.rounded')).toMatch(/border-radius: var\(--rounded-radius\);/);
    expect(rule(read('lib/components/editor/NoteLookPreview.svelte'), '.plain')).toMatch(/border-radius: var\(--rounded-radius\);/);
    // The same preview edge as the folder's Rounded preview: outside, 1.5px, only when the colour needs it.
    expect(rule(read('lib/components/editor/NoteLookPreview.svelte'), '.plain.edged')).toMatch(/box-shadow: 0 0 0 1\.5px var\(--edge\);/);
  });

  it('no "Plain" look is left in user-facing text: the shipped UI, the USER_GUIDE and the CHANGELOG', () => {
    const hits: string[] = [];
    for (const f of shippedFiles(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        if (/['"`>]Plain['"`<]/.test(line)) hits.push(`${f}:${i + 1}: ${line.trim()}`);
      });
    }
    for (const doc of ['USER_GUIDE.md', 'CHANGELOG.md']) {
      readFileSync(join(REPO, doc), 'utf8').split('\n').forEach((line, i) => {
        if (/\*{1,2}Plain\*{1,2}/.test(line)) hits.push(`${doc}:${i + 1}: ${line.trim()}`);
      });
    }
    expect(hits).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('roundedLook', shippedFiles(SRC), 300));
});
