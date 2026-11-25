// Guard (Task 66c): the grid's units (half-steps) are internal and never appear in visible text.
// A string or markup line in shipped source that says "half-step" fails; comments are allowed to.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function shipped(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shipped(p));
    else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
  }
  return out;
}

describe('grid units stay out of visible text', () => {
  it('no "half-step" outside comments in shipped source', () => {
    const bad: string[] = [];
    for (const f of shipped(SRC)) {
      readFileSync(f, 'utf8').split('\n').forEach((line, i) => {
        const t = line.trim();
        if (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*') || t.startsWith('<!--')) return;
        const code = line.replace(/\s\/\/\s.*$/, '').replace(/\/\*.*?\*\//g, '');
        if (/half[- ]?steps?/i.test(code)) bad.push(`${f.slice(SRC.length + 1)}:${i + 1}`);
      });
    }
    expect(bad).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('gridUnitsGuard', shipped(SRC), 300));
});
