// Task 94c guard: a setting that can differ for a dashboard goes back to the global setting one way only: untick
// "Different for this dashboard". There is no separate "Use the global setting" button (it said the same thing twice
// and could not be pressed while unticked). Test files are left out (they check the button is gone).
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function sourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...sourceFiles(p));
    else if (/\.(svelte|ts|css)$/.test(name) && !/\.test\.ts$/.test(name)) out.push(p);
  }
  return out;
}

const WORDS = /use[ -]the[ -]global[ -]setting|use-global/i;

describe('no "Use the global setting" button', () => {
  it('sees the words', () => {
    expect(WORDS.test('Use the global setting')).toBe(true);
    expect(WORDS.test('class="use-global"')).toBe(true);
    expect(WORDS.test('Global setting: 5 minutes')).toBe(false);
  });

  it('no source file under frontend/src has it', () => {
    const found: string[] = [];
    for (const f of sourceFiles(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        if (WORDS.test(line)) found.push(`${f.slice(SRC.length + 1)}:${i + 1}: ${line.trim()}`);
      });
    }
    expect(found).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('noUseGlobalButtonGuard', sourceFiles(SRC), 300));
});
