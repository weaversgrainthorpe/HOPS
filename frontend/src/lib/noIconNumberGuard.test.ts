// Task 89 guard: HOPS recognises a site by its icon, and shows the icon's picture. The icon's number (its
// internal key) is never shown or asked for, so no UI text says "icon number". Test files are left out
// (they check that the words are gone). The fingerprints CSV keeps its "hash" column header: that is a
// file for sharing, not screen text, and it isn't these words.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';

const SRC = resolve(process.cwd(), 'src');

function sourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...sourceFiles(p));
    else if (/\.(svelte|ts)$/.test(name) && !/\.test\.ts$/.test(name)) out.push(p);
  }
  return out;
}

const WORDS = /icon[ -]numbers?\b/i;

describe('no icon numbers in the UI', () => {
  it('sees the words', () => {
    expect(WORDS.test("No icon number: this site's icon couldn't be read.")).toBe(true);
    expect(WORDS.test('Site icon numbers (one per line)')).toBe(true);
    expect(WORDS.test('Site icons')).toBe(false);
  });

  it('no source file under frontend/src says "icon number"', () => {
    const found: string[] = [];
    for (const f of sourceFiles(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        if (WORDS.test(line)) found.push(`${f.slice(SRC.length + 1)}:${i + 1}: ${line.trim()}`);
      });
    }
    expect(found).toEqual([]);
  });
});
