// Clipboard guard (consistency audit X1, 2026-11-17). Only lib/utils/clipboard.ts may call
// `navigator.clipboard`: it is undefined on plain http, so a direct call makes Copy fail there for
// everyone running HOPS at home. Everything else goes through copyText (or CopyButton).
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
    else if (/\.(ts|svelte)$/.test(name) && !/\.(test|spec)\.ts$/.test(name)) out.push(p);
  }
  return out;
}

describe('clipboard use', () => {
  it('navigator.clipboard appears only in lib/utils/clipboard.ts', () => {
    const bad = shippedFiles(SRC)
      .map((f) => f.slice(SRC.length + 1))
      .filter((rel) => rel !== join('lib', 'utils', 'clipboard.ts'))
      .filter((rel) => /navigator\s*(\.\s*clipboard|\[\s*['"`]clipboard['"`]\s*\])/.test(readFileSync(join(SRC, rel), 'utf8')));
    expect(bad, `use copyText from $lib/utils/clipboard instead in: ${bad.join(', ')}`).toEqual([]);
  });

  // UI rulebook 56 (Task 74, audit D13): every copy is the shared CopyButton, with its one success toast,
  // its tick and its one failure sentence (copyFailText).
  it('copyText is called only by CopyButton', () => {
    const bad = shippedFiles(SRC)
      .map((f) => f.slice(SRC.length + 1))
      .filter((rel) => rel !== join('lib', 'utils', 'clipboard.ts') && rel !== join('lib', 'components', 'shared', 'CopyButton.svelte'))
      .filter((rel) => /\bcopyText\(/.test(readFileSync(join(SRC, rel), 'utf8')));
    expect(bad).toEqual([]);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('clipboardGuard', shippedFiles(SRC), 300));
});
