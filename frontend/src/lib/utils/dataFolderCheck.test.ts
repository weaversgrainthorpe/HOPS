import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { DATA_FOLDER_CHECK, DATA_FOLDER_CHECK_SENTENCE, DATA_FOLDER_WHERE } from './reportWhere';

// Review 3.6e-g H6 (tenet 12, R28): HOPS's one data-folder sentence is the same words on both sides.
const GO = resolve(process.cwd(), '../backend/internal/plainerr/plainerr.go');

/** A Go constant's value (in a const block or not), its string literals joined and its names put in from the same file. */
function goValue(src: string, name: string): string {
  const m = src.match(new RegExp(`^\\s*(?:const )?${name}\\s+=\\s+(.+)$`, 'm'));
  if (!m) throw new Error(`no Go constant ${name}`);
  return m[1].split(' + ').map((p) => (p.trim().startsWith('"') ? JSON.parse(p.trim()) : goValue(src, p.trim()))).join('');
}

describe('the data-folder sentence', () => {
  it('is the server\'s words, both forms', () => {
    const go = readFileSync(GO, 'utf8');
    expect(DATA_FOLDER_CHECK).toBe('check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)');
    expect(goValue(go, 'DataFolderCheck')).toBe(DATA_FOLDER_CHECK);
    expect(goValue(go, 'DataFolderWhere')).toBe(DATA_FOLDER_WHERE);
    expect(goValue(go, 'DataFolderCheckSentence')).toBe(DATA_FOLDER_CHECK_SENTENCE);
    expect(DATA_FOLDER_CHECK_SENTENCE).toBe('Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)');
  });
});
